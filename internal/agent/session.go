package agent

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// State is where a session is (design-agents.md 7.2).
type State string

// The states.
const (
	StateOff      State = "off"      // nothing runs
	StateStarting State = "starting" // the agent is checked, started and set up
	StateSignIn   State = "signin"   // the person has to sign in
	StateReady    State = "ready"    // waits for a prompt
	StateWorking  State = "working"  // one turn runs
	StateStopping State = "stopping" // the turn is asked to stop
	StateEnded    State = "ended"    // over, with a reason
)

// ErrClosed refuses a session that was closed for good.
var ErrClosed = errors.New("the assistant was closed")

// Open starts one conversation of a session: it checks and prepares the agent,
// offers it the tools and runs its Runner. release frees what was made for the
// conversation and is called once, after the conversation is over; it is nil
// when err is not.
type Open func(ctx context.Context, authMethod string) (conversation Conversation, release func(), err error)

// SessionConfig says how a session is run.
type SessionConfig struct {
	Open Open
	// OnState is told every change, with the reason for StateEnded. It must
	// return at once and must not call the session.
	OnState func(state State, reason string)
	// Idle and TurnLimit default to IdleLimit and TurnLimit.
	Idle, TurnLimit time.Duration
}

// Session is one conversation with an agent over time. It starts the agent with
// the first prompt, ends it when it rests, and never restarts it silently: after
// an end, the next prompt starts a new conversation and the state says so.
type Session struct {
	config SessionConfig

	mu      sync.Mutex
	state   State
	current Conversation
	release func()
	stop    context.CancelFunc // stops the start or the turn that runs
	idle    *time.Timer
	idleGen int
	closed  bool
	work    sync.WaitGroup // the start or turn that runs
}

// NewSession returns a session in which nothing runs yet.
func NewSession(config SessionConfig) *Session {
	if config.Idle <= 0 {
		config.Idle = IdleLimit
	}
	if config.TurnLimit <= 0 {
		config.TurnLimit = TurnLimit
	}
	return &Session{config: config, state: StateOff}
}

// State returns where the session is.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Conversation returns the running conversation, or nil.
func (s *Session) Conversation() Conversation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// set changes the state. s.mu must be held.
func (s *Session) set(state State, reason string) {
	if s.state == state {
		return
	}
	s.state = state
	logger.Log.Debug("agent: session", slog.String("state", string(state)), slog.String("reason", reason))
	if s.config.OnState != nil {
		s.config.OnState(state, reason)
	}
}

// Prompt runs one turn, starting the agent first if it does not run. It returns
// ErrBusy while a start or a turn runs.
func (s *Session) Prompt(ctx context.Context, blocks []Block) (Turn, error) {
	ctx, cancel, err := s.begin(ctx)
	if err != nil {
		return Turn{}, err
	}
	defer s.finish(cancel)

	conversation := s.Conversation()
	if conversation == nil {
		if conversation, err = s.start(ctx, ""); err != nil {
			return Turn{}, err
		}
	}
	// A stop that came during the start sends nothing to the agent.
	if ctx.Err() != nil {
		s.mu.Lock()
		if s.current == conversation {
			s.set(StateReady, "")
		}
		s.mu.Unlock()
		return Turn{Stop: StopCancelled}, nil
	}
	turnCtx, endTurn := context.WithTimeout(ctx, s.config.TurnLimit)
	defer endTurn()
	s.mu.Lock()
	if s.state != StateStopping {
		s.set(StateWorking, "")
	}
	s.mu.Unlock()
	turn, err := conversation.Prompt(turnCtx, blocks)
	if turn.Stop == StopCancelled && ctx.Err() == nil && errors.Is(turnCtx.Err(), context.DeadlineExceeded) {
		turn.Stop = StopTurnLimit
	}

	var ended *EndedError
	var signIn *SignInError
	switch {
	case errors.As(err, &ended):
		s.drop(conversation, StateEnded, ended.Reason)
		return turn, err
	case errors.As(err, &signIn):
		s.drop(conversation, StateSignIn, "")
		return turn, err
	}
	s.mu.Lock()
	if s.current == conversation {
		s.set(StateReady, "")
	}
	s.mu.Unlock()
	return turn, err
}

// SignIn starts the agent with the way to sign in that the person chose, or
// again after they signed in elsewhere.
func (s *Session) SignIn(ctx context.Context, authMethod string) error {
	ctx, cancel, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer s.finish(cancel)
	if s.Conversation() != nil {
		return nil
	}
	if _, err := s.start(ctx, authMethod); err != nil {
		return err
	}
	s.mu.Lock()
	s.set(StateReady, "")
	s.mu.Unlock()
	return nil
}

// begin takes the session for one start or turn.
func (s *Session) begin(ctx context.Context) (context.Context, context.CancelFunc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return nil, nil, ErrClosed
	case s.stop != nil:
		return nil, nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(ctx)
	s.stop = cancel
	s.idleGen++
	if s.idle != nil {
		s.idle.Stop()
	}
	s.work.Add(1)
	return ctx, cancel, nil
}

func (s *Session) finish(cancel context.CancelFunc) {
	cancel()
	defer s.work.Done()
	s.mu.Lock()
	s.stop = nil
	var over Conversation
	var release func()
	switch {
	case s.current == nil || s.closed:
	case isOver(s.current):
		// It ended after its turn returned, while watch saw a busy session.
		over = s.current
		release = s.take(StateEnded, endReason(over))
	default:
		generation := s.idleGen
		s.idle = time.AfterFunc(s.config.Idle, func() { s.rest(generation) })
	}
	s.mu.Unlock()
	if over != nil {
		_ = closeConversation(context.Background(), over, release) // logged there
	}
}

func isOver(conversation Conversation) bool {
	select {
	case <-conversation.Done():
		return true
	default:
		return false
	}
}

func endReason(conversation Conversation) string {
	if err := conversation.Err(); err != nil {
		return err.Reason
	}
	return "The assistant stopped"
}

// start opens a conversation and watches for its end.
func (s *Session) start(ctx context.Context, authMethod string) (Conversation, error) {
	s.mu.Lock()
	s.set(StateStarting, "")
	s.mu.Unlock()
	conversation, release, err := s.config.Open(ctx, authMethod)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		var signIn *SignInError
		var ended *EndedError
		switch {
		case errors.As(err, &signIn):
			s.set(StateSignIn, "")
		case errors.As(err, &ended):
			s.set(StateEnded, ended.Reason)
		case ctx.Err() != nil:
			s.set(StateOff, "")
		default:
			s.set(StateEnded, "The assistant could not be started")
		}
		return nil, err
	}
	if s.closed {
		s.mu.Unlock()
		// ctx is cancelled by now, and release must wait for the program's end.
		_ = closeConversation(context.WithoutCancel(ctx), conversation, release) // logged there
		s.mu.Lock()
		return nil, ErrClosed
	}
	s.current, s.release = conversation, release
	go s.watch(conversation)
	return conversation, nil
}

// watch notices a conversation that ends while it rests.
func (s *Session) watch(conversation Conversation) {
	<-conversation.Done()
	s.mu.Lock()
	if s.current != conversation || s.stop != nil || s.closed {
		// A turn that runs notices by itself, and Close ends everything.
		s.mu.Unlock()
		return
	}
	s.discard(StateEnded, endReason(conversation))
}

// drop takes a conversation that is over out of the session.
func (s *Session) drop(conversation Conversation, state State, reason string) {
	s.mu.Lock()
	if s.current != conversation || s.closed {
		s.mu.Unlock()
		return
	}
	s.discard(state, reason)
}

// discard takes the current conversation out and closes it. s.mu is held on
// entry and released here; the session must not be closed.
func (s *Session) discard(state State, reason string) {
	conversation := s.current
	release := s.take(state, reason)
	s.work.Add(1) // Close waits for this too
	s.mu.Unlock()
	defer s.work.Done()
	_ = closeConversation(context.Background(), conversation, release) // logged there
}

// take removes the current conversation and returns what frees it. s.mu is held.
func (s *Session) take(state State, reason string) (release func()) {
	release = s.release
	s.current, s.release = nil, nil
	s.set(state, reason)
	return release
}

// rest ends an agent that was not used for a while.
func (s *Session) rest(generation int) {
	s.mu.Lock()
	// Checked and taken out in one step, so that a prompt that begins now starts
	// a new agent and is not handed one that is being closed.
	if generation != s.idleGen || s.stop != nil || s.current == nil || s.closed {
		s.mu.Unlock()
		return
	}
	s.discard(StateOff, "")
}

func closeConversation(ctx context.Context, conversation Conversation, release func()) error {
	ctx, cancel := context.WithTimeout(ctx, CancelGrace+CloseGrace)
	defer cancel()
	err := conversation.Close(ctx)
	if err != nil {
		logger.Log.Warn("agent: failed to end a conversation", slog.Any("error", err))
	}
	if release != nil {
		release()
	}
	return err
}

// Stop asks what runs, a start or a turn, to stop.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		return
	}
	if s.state == StateWorking {
		s.set(StateStopping, "")
	}
	s.stop()
}

// Close ends everything. The session can't be used afterwards. It ends a running
// conversation itself and does not first wait for the turn, whose agent may not
// answer.
func (s *Session) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	if s.stop != nil {
		s.stop()
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	conversation := s.current
	var release func()
	if conversation != nil {
		release = s.take(StateOff, "")
	}
	s.mu.Unlock()

	// Reported although everything else is ended too: the program may still run,
	// and who wants to delete its files has to know.
	var closeErr error
	if conversation != nil {
		closeErr = closeConversation(ctx, conversation, release)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.work.Wait()
	}()
	select {
	case <-done:
		return closeErr
	case <-ctx.Done():
		return errors.Join(closeErr, ctx.Err())
	}
}
