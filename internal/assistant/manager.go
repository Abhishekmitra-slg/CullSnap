// Package assistant runs the conversation the person has with an assistant
// about a folder: its turns, the tools it is given, their limits and the record
// of what it did. Nothing here marks, moves or spends anything.
package assistant

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/review"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrNoSession refuses what needs a conversation while there is none.
	ErrNoSession = errors.New("no conversation is open")
	// ErrBusy refuses a second turn while one runs.
	ErrBusy = errors.New("the assistant is still working")
	// ErrClosed refuses everything once the app is closing.
	ErrClosed = errors.New("the assistant was closed")
)

// Assistant is the one the person talks to.
type Assistant struct {
	ID, Name string
	// Model and SendsTo are for the record, as far as they are known.
	Model, SendsTo string
	// Builtin is CullSnap's own assistant.
	Builtin bool
	// Money says what a conversation with CullSnap's own assistant may cost now
	// and what "go on" adds to it, in cents. Both are 0 where it is counted in
	// tokens. It is nil for other assistants.
	Money func() (limit, more int)
}

// Prepared is an assistant that is checked and ready to start.
type Prepared struct {
	Runner agent.Runner
	Launch agent.Launch
	// Release frees what was made for the conversation. It may be nil.
	Release func()
	// Own makes the runner of CullSnap's own assistant, which is given what the
	// conversation may do. Runner and Launch are then not used.
	Own func(actions.Scope) (agent.Runner, error)
}

// Record is where turns and tool calls are written down.
type Record interface {
	StartRun(run trace.NewRun) (trace.By, error)
	EndRun(by trace.By, outcome trace.Outcome, photos int) error
	SaveAgentTurn(turn trace.TurnUse) error
	SaveAgentAction(run int64, action, decision string, photos int, result string) error
}

// Deps is what a Manager needs.
type Deps struct {
	Tools  *actions.List
	Review *review.Service
	Record Record
	// Prepare checks the assistant and makes what starts it. It refuses one the
	// person has not agreed to.
	Prepare func(ctx context.Context, assistantID, authMethod string) (Prepared, error)
	// Rules returns what the person allows, as it is now. It may be nil.
	Rules func(ctx context.Context) ([]permission.Rule, error)
	// Emit sends the window an event. It must return at once and must not call
	// the Manager.
	Emit func(event string, payload any)
	// Ended says that a conversation is over and its requests are closed. It may
	// be nil, and must not call the Manager.
	Ended func()
	// RuntimeDir is CullSnap's, Program its own executable, which an assistant
	// starts as the bridge to its tools, and Version its version.
	RuntimeDir, Program, Version string
}

// ending is the ending of one conversation's program.
type ending struct {
	done chan struct{} // closed once it is over
	err  error         // set before done closes
}

// Manager holds the one conversation.
type Manager struct {
	deps Deps

	mu      sync.Mutex
	opened  int64 // conversations so far
	current *conversation
	// ending holds the conversations whose programs are still being ended.
	ending map[*conversation]*ending
	closed bool
	// work counts what Close waits for: turns that still write to the record,
	// and stops and sign-ins, which start or end the program.
	work sync.WaitGroup
	// summing holds, by run, the turns whose suggestions wait to be summed up.
	summing map[int64]int
	// turns numbers the turns of all conversations, so that a late event of an
	// old one is not taken for one of the new.
	turns atomic.Int64
}

// New returns a manager without a conversation.
func New(deps Deps) *Manager { return &Manager{deps: deps} }

// Start opens a conversation about a folder. It ends the one before; the window
// asks first if a turn runs. The program starts with the first prompt.
func (m *Manager) Start(ctx context.Context, who Assistant, dir string) error {
	if err := m.Stop(ctx); err != nil {
		return err
	}
	c := newConversation(m, who, dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opened++
	c.number = m.opened
	if m.closed {
		return ErrClosed
	}
	if m.current != nil {
		return ErrBusy
	}
	m.current = c
	logger.Log.Debug("assistant: conversation opened", slog.String("assistant", who.ID))
	return nil
}

// Stop ends the conversation and everything it started. Its suggestions stay.
func (m *Manager) Stop(ctx context.Context) error {
	return m.stop(ctx, func(*conversation) bool { return true })
}

// StopIf ends the conversation if it is with the assistant of this id, and waits
// also for one that another call is ending: the caller is about to delete or
// replace the program's files, which must not run by then.
func (m *Manager) StopIf(ctx context.Context, id string) error {
	if err := m.stop(ctx, func(c *conversation) bool { return c.who.ID == id }); err != nil {
		return err
	}
	m.mu.Lock()
	var others []*ending
	for c, e := range m.ending {
		if c.who.ID == id {
			others = append(others, e)
		}
	}
	m.mu.Unlock()
	for _, e := range others {
		select {
		case <-e.done:
			if e.err != nil {
				return fmt.Errorf("failed to end the conversation: %w", e.err)
			}
		case <-ctx.Done():
			return fmt.Errorf("failed to wait for the conversation to end: %w", ctx.Err())
		}
	}
	return nil
}

func (m *Manager) stop(ctx context.Context, ends func(*conversation) bool) error {
	m.mu.Lock()
	c := m.current
	if c != nil && !ends(c) {
		c = nil
	}
	var e *ending
	if c != nil {
		m.current = nil
		m.work.Add(1)
		e = &ending{done: make(chan struct{})}
		if m.ending == nil {
			m.ending = map[*conversation]*ending{}
		}
		m.ending[c] = e
	}
	m.mu.Unlock()
	if c == nil {
		return nil
	}
	defer m.work.Done()
	defer func() {
		m.mu.Lock()
		delete(m.ending, c)
		m.mu.Unlock()
		close(e.done)
	}()
	// From now on its tools are refused, also while the program is ending.
	c.finish()
	err := c.session.Close(ctx)
	e.err = err
	m.deps.Review.Requests().Close(c.who.ID)
	if m.deps.Ended != nil {
		m.deps.Ended()
	}
	if err != nil {
		return fmt.Errorf("failed to end the conversation: %w", err)
	}
	return nil
}

// Close ends the conversation for good and waits until its turn is written down
// and the program has ended, also one that another call is ending already, so
// that the database can be closed and the app can exit after it.
func (m *Manager) Close(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	err := m.Stop(ctx)
	done := make(chan struct{})
	go func() {
		m.work.Wait()
		close(done)
	}()
	select {
	case <-done:
		return err
	case <-ctx.Done():
		return errors.Join(err, fmt.Errorf("the conversation has not ended: %w", ctx.Err()))
	}
}

// AssistantID says which assistant the conversation is with, "" without one.
func (m *Manager) AssistantID() string {
	if c := m.conversation(); c != nil {
		return c.who.ID
	}
	return ""
}

// Number tells conversations apart: it differs for each one, and is 0 without one.
func (m *Manager) Number() int64 {
	if c := m.conversation(); c != nil {
		return c.number
	}
	return 0
}

// Folder returns the folder of the conversation, or "".
func (m *Manager) Folder() string {
	if c := m.conversation(); c != nil {
		return c.dir
	}
	return ""
}

func (m *Manager) conversation() *conversation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

// Ask runs one turn and returns when it is over.
func (m *Manager) Ask(ctx context.Context, blocks []agent.Block) (agent.Turn, error) {
	c, err := m.take()
	if err != nil {
		return agent.Turn{}, err
	}
	defer m.work.Done()
	return c.ask(ctx, blocks)
}

// take returns the conversation and counts work on it, which Close waits for.
func (m *Manager) take() (*conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil {
		return nil, ErrNoSession
	}
	m.work.Add(1)
	return m.current, nil
}

// SetDirect turns on or off that the assistant of this conversation marks, by
// itself, photos that have no mark.
func (m *Manager) SetDirect(on bool) error {
	c := m.conversation()
	if c == nil {
		return ErrNoSession
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.direct = on
	logger.Log.Debug("assistant: marking by itself", slog.Bool("on", on))
	return nil
}

// Continue grants the same amount again after a limit and lets the assistant go
// on.
func (m *Manager) Continue(ctx context.Context) (agent.Turn, error) {
	c := m.conversation()
	if c == nil {
		return agent.Turn{}, ErrNoSession
	}
	c.grant()
	return m.Ask(ctx, []agent.Block{{Text: "Continue."}})
}

// Cancel asks the running turn to stop.
func (m *Manager) Cancel() {
	if c := m.conversation(); c != nil {
		c.halt()
		c.session.Stop()
	}
}

// SignIn signs in with a method that the assistant offered.
func (m *Manager) SignIn(ctx context.Context, method string) error {
	c, err := m.take()
	if err != nil {
		return err
	}
	defer m.work.Done()
	if err := c.session.SignIn(ctx, method); err != nil {
		return fmt.Errorf("failed to sign in: %w", err)
	}
	return nil
}

// Models lists the models of the running assistant and the one in use.
func (m *Manager) Models() (models []agent.Model, current string) {
	if c := m.conversation(); c != nil {
		if running := c.session.Conversation(); running != nil {
			return running.Models()
		}
	}
	return nil, ""
}

// SetModel chooses a model of the assistant who for the next turns. Only one of
// its list is taken. It returns ErrNoSession where that assistant does not run.
func (m *Manager) SetModel(ctx context.Context, who, id string) error {
	c := m.conversation()
	if c == nil || c.who.ID != who {
		return ErrNoSession
	}
	running := c.session.Conversation()
	if running == nil {
		return ErrNoSession
	}
	if err := running.SetModel(ctx, id); err != nil {
		return fmt.Errorf("failed to choose the model: %w", err)
	}
	return nil
}

// PhotoIDs returns the ids under which the assistant knows these photos of its
// folder, which is how CullSnap names photos to it.
func (m *Manager) PhotoIDs(files []string) []string {
	c := m.conversation()
	if c == nil {
		return nil
	}
	ids := make([]string, len(files))
	for i, file := range files {
		ids[i] = c.ids.Photo(file)
	}
	return ids
}

// PhotoPaths returns the photos behind the ids that the assistant writes, in the
// same order, with "" for an id that it was never given.
func (m *Manager) PhotoPaths(ids []string) []string {
	c := m.conversation()
	paths := make([]string, len(ids))
	if c == nil {
		return paths
	}
	for i, id := range ids {
		path, err := c.ids.PhotoPath(id)
		if err == nil {
			paths[i] = path
		}
	}
	return paths
}

// Suggested tells the window how the suggestions of a run stand now. A run of
// another caller than this conversation is left to its own.
func (m *Manager) Suggested(run int64) {
	c := m.conversation()
	if c == nil {
		return
	}
	turn, ours := c.turnOf(run)
	if !ours {
		return
	}
	// Summing up looks at every file of the run. That is not done inside the
	// call that stored, which a drive that hangs would make fail, and only once
	// for the calls that come close together.
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, waiting := m.summing[run]; waiting || m.closed {
		return
	}
	if m.summing == nil {
		m.summing = map[int64]int{}
	}
	m.summing[run] = turn
	m.work.Add(1)
	go func() {
		defer m.work.Done()
		time.Sleep(sumWait)
		m.sumUp(run)
	}()
}

// sumWait is how long the calls of one turn are gathered before they are summed up.
const sumWait = 300 * time.Millisecond

// sumUp tells the window of a run that waits for it. A turn does so as it ends,
// so that its card is there when the assistant is ready again.
func (m *Manager) sumUp(run int64) {
	// Before the read: what is stored from here on is summed up again.
	m.mu.Lock()
	turn, waiting := m.summing[run]
	delete(m.summing, run)
	m.mu.Unlock()
	if !waiting {
		return
	}
	proposal, err := m.deps.Review.Proposal(run)
	if err != nil {
		logger.Log.Error("assistant: failed to sum up the suggestions", slog.Any("error", err))
		return
	}
	m.deps.Emit(EventProposal, summary(turn, proposal))
}

// Offered shows the person the offer to see these photos. It reports whether the
// run was of this conversation.
func (m *Manager) Offered(run int64, files []string) bool {
	c := m.conversation()
	if c == nil {
		return false
	}
	turn, ours := c.turnOf(run)
	if ours {
		m.deps.Emit(EventShow, ShowEvent{Turn: turn, Files: files})
	}
	return ours
}

// Asked shows the person a request of this conversation, made in the turn of
// run. ok is false if the run was of another caller.
func (m *Manager) Asked(run int64, event RequestEvent) (shown RequestEvent, name string, ok bool) {
	c := m.conversation()
	if c == nil {
		return event, "", false
	}
	turn, ours := c.turnOf(run)
	event.Turn = turn
	return event, c.who.Name, ours
}

// Heard keeps what the person wrote in this conversation, which is where a name
// that the assistant gives someone has to come from.
func (m *Manager) Heard(text string) {
	if c := m.conversation(); c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.said = append(c.said, text)
	}
}
