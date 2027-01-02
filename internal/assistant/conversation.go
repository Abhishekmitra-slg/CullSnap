package assistant

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/agent/toolserver"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/review"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// conversation is what belongs to one conversation about one folder: it is the
// caller its tools see (actions.Scope), with the desk its suggestions wait at,
// and the Sink of the program that runs it.
type conversation struct {
	number int64 // of the Manager, set once
	*review.Desk

	m       *Manager
	who     Assistant
	dir     string
	ids     *actions.IDs
	session *agent.Session
	text    *textBatch

	mu      sync.Mutex
	turn    *turnState // nil outside a turn
	over    bool       // the conversation is being ended
	running agent.Conversation
	runs    map[int64]int // the runs of this conversation and their turns
	calls   int           // of the conversation
	maxCall int
	seen    int // pictures
	maxSeen int
	said    []string // what the person wrote, for Quoted
	cost    float64  // as the running program last reported it
	total   float64  // of the whole conversation
	// direct is the person's switch "let it mark photos itself". It is off at
	// the start of every conversation and kept nowhere.
	direct bool
}

type turnState struct {
	number int
	// ctx ends when the turn is stopped or over, and the calls of the turn with it.
	ctx      context.Context
	cancel   context.CancelFunc
	stopping bool
	// by is the turn's run in the record, made when it is first needed: by then
	// the program runs and says which model it uses.
	by       trace.By
	recorded bool

	calls    int
	pictures int
	steps    int
	open     map[int]openCall // by step
	cost     *float64
	currency string
	told     map[string]bool // the limits that were said once
}

// openCall is a call that has not returned.
type openCall struct {
	action string
	step   StepEvent
}

// turnKey marks the context of a call with its turn.
type turnKey struct{}

var (
	_ actions.Scope   = (*conversation)(nil)
	_ actions.Desk    = (*conversation)(nil)
	_ actions.Watcher = (*conversation)(nil)
	_ actions.Quoter  = (*conversation)(nil)
	_ agent.Sink      = (*conversation)(nil)
)

func newConversation(m *Manager, who Assistant, dir string) *conversation {
	c := &conversation{
		m: m, who: who, dir: dir, ids: actions.NewIDs(), runs: map[int64]int{},
		maxCall: agent.CallsPerSession, maxSeen: agent.PicturesPerSession,
	}
	c.Desk = m.deps.Review.Desk(who.ID, c)
	c.text = newTextBatch(m.deps.Emit)
	c.session = agent.NewSession(agent.SessionConfig{
		Open: c.open,
		OnState: func(state agent.State, reason string) {
			m.deps.Emit(EventState, StateEvent{State: string(state), Reason: reason})
		},
	})
	return c
}

// open starts the program with a tool server of its own.
func (c *conversation) open(ctx context.Context, authMethod string) (agent.Conversation, func(), error) {
	deps := &c.m.deps
	prepared, err := deps.Prepare(ctx, c.who.ID, authMethod)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to prepare the assistant: %w", err)
	}
	release := func() {
		if prepared.Release != nil {
			prepared.Release()
		}
	}
	if prepared.Own != nil {
		return c.openOwn(ctx, prepared, release)
	}
	server, err := toolserver.NewServer(ctx, deps.Tools, c, deps.Version)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("failed to make the assistant's tools: %w", err)
	}
	listener, err := listen(deps.RuntimeDir, prepared.Launch, server.Handle)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("failed to offer the assistant's tools: %w", err)
	}
	closeAll := func() {
		if err := listener.Close(); err != nil {
			logger.Log.Warn("assistant: failed to close the tool server", slog.Any("error", err))
		}
		release()
	}
	running, err := prepared.Runner.Start(ctx, prepared.Launch,
		agent.Tools{Server: listener.Spec(deps.Program), Asked: server.Asked()}, c)
	if err != nil {
		closeAll()
		return nil, nil, fmt.Errorf("failed to start the assistant: %w", err)
	}
	c.mu.Lock()
	c.running, c.cost = running, 0
	c.mu.Unlock()
	return running, closeAll, nil
}

// listen opens the socket the program reaches its tools on, which has to be one
// that its lock lets it use.
func listen(runtimeDir string, launch agent.Launch, handler toolserver.Handler) (*toolserver.Listener, error) {
	if launch.Lock != nil && lock.NoLocalSockets {
		return toolserver.ListenLoopback(handler)
	}
	return toolserver.Listen(runtimeDir, handler)
}

// openOwn starts CullSnap's own assistant, which calls the tools itself and so
// needs no server for them.
func (c *conversation) openOwn(ctx context.Context, prepared Prepared, release func()) (agent.Conversation, func(), error) {
	runner, err := prepared.Own(c)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("failed to start the assistant: %w", err)
	}
	running, err := runner.Start(ctx, prepared.Launch, agent.Tools{}, c)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("failed to start the assistant: %w", err)
	}
	c.mu.Lock()
	c.running, c.cost = running, 0
	c.mu.Unlock()
	return running, release, nil
}

// ask runs one turn and writes it down.
func (c *conversation) ask(ctx context.Context, blocks []agent.Block) (agent.Turn, error) {
	turn, err := c.begin()
	if err != nil {
		return agent.Turn{}, err
	}
	return c.prompt(ctx, turn, blocks)
}

// prompt gives a begun turn to the program and ends it.
func (c *conversation) prompt(ctx context.Context, turn *turnState, blocks []agent.Block) (result agent.Turn, err error) {
	// The turn's context is the parent, so that a stop counts at once, also one
	// that comes before the session has taken the turn.
	bound, cancel := context.WithCancel(turn.ctx)
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()

	// Deferred, so that a panic does not leave the turn open for the tools.
	failure := errPanicked
	defer func() { c.end(turn, result, failure) }()
	result, err = c.session.Prompt(bound, blocks)
	failure = err
	if err != nil {
		return result, fmt.Errorf("the turn failed: %w", err)
	}
	return result, nil
}

var errPanicked = errors.New("the turn ended in a panic")

func (c *conversation) begin() (*turnState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.over:
		return nil, agent.ErrClosed
	case c.turn != nil:
		return nil, ErrBusy
	}
	turn := &turnState{number: int(c.m.turns.Add(1)), open: map[int]openCall{}, told: map[string]bool{}}
	turn.ctx, turn.cancel = context.WithCancel(context.Background())
	c.turn = turn
	c.text.start(turn.number)
	return turn, nil
}

// record makes the turn's run, if it has none yet. c.mu must be held.
func (c *conversation) record(turn *turnState) error {
	if turn.recorded {
		return nil
	}
	model := c.who.Model
	if c.running != nil {
		if models, current := c.running.Models(); slices.ContainsFunc(models, func(m agent.Model) bool { return m.ID == current }) {
			model = modelName(current)
		}
	}
	by, err := c.m.deps.Record.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindAssistant, Ref: c.who.ID, Name: c.who.Name, Model: model, SendsTo: c.who.SendsTo},
		Kind:   trace.RunTurn, Dir: c.dir,
	})
	if err != nil {
		return fmt.Errorf("failed to record the turn: %w", err)
	}
	turn.by, turn.recorded = by, true
	c.runs[by.Run()] = turn.number
	return nil
}

// modelName is a model's id as the record keeps it: it is the program's text.
func modelName(id string) string {
	name := []rune(strings.Map(func(r rune) rune {
		if unicode.IsGraphic(r) {
			return r
		}
		return -1
	}, id))
	return string(name[:min(len(name), 100)])
}

// halt refuses the tools of the running turn from now on.
func (c *conversation) halt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turn != nil {
		c.turn.stopping = true
		c.turn.cancel()
	}
}

// finish halts the conversation for good.
func (c *conversation) finish() {
	c.mu.Lock()
	c.over = true
	c.mu.Unlock()
	c.halt()
}

// live returns the turn that tools may work for now. c.mu must be held.
func (c *conversation) live() (*turnState, error) {
	if c.turn == nil || c.turn.stopping || c.over {
		return nil, actions.Errorf(actions.CodeRefused, "tools work only while you answer the person")
	}
	return c.turn, nil
}

// end closes the turn. The run is ended first, so that a call that is still on
// its way can add nothing after its lines were written. Such a call is written
// down here, as the database may be closed by the time it returns.
func (c *conversation) end(turn *turnState, result agent.Turn, promptErr error) {
	c.text.flush()
	c.mu.Lock()
	stopped := turn.stopping
	turn.stopping = true
	turn.cancel()
	c.turn = nil
	if err := c.record(turn); err != nil {
		c.mu.Unlock()
		logger.Log.Error("assistant: failed to record a turn", slog.Any("error", err))
		return
	}
	for _, number := range slices.Sorted(maps.Keys(turn.open)) {
		call := turn.open[number]
		c.save(turn, call.action, "", 0, "unfinished")
		call.step.Done = true
		c.m.deps.Emit(EventStep, call.step)
	}
	clear(turn.open)
	record := trace.TurnUse{
		Run: turn.by.Run(), Calls: turn.calls, Pictures: turn.pictures,
		Cost: turn.cost, CostCurrency: turn.currency,
	}
	c.mu.Unlock()
	if usage := result.Usage; usage != nil {
		record.TokensIn, record.TokensOut, record.TokensTotal = &usage.Input, &usage.Output, &usage.Total
	}

	outcome := trace.OutcomeDone
	var signIn *agent.SignInError
	switch {
	case errors.As(promptErr, &signIn), errors.Is(promptErr, context.Canceled),
		errors.Is(promptErr, agent.ErrClosed), errors.Is(promptErr, agent.ErrBusy):
		outcome = trace.OutcomeStopped
	case promptErr != nil:
		outcome = trace.OutcomeFailed
	case result.Stop == agent.StopTurnLimit:
		outcome = trace.OutcomeLimit
		c.m.deps.Emit(EventLimit, LimitEvent{Turn: turn.number, What: LimitTime, More: int(agent.TurnLimit.Minutes())})
	case stopped, result.Stop == agent.StopCancelled:
		outcome = trace.OutcomeStopped
	case result.Stop == agent.StopBudget:
		outcome = trace.OutcomeLimit
		event := LimitEvent{Turn: turn.number, What: LimitBudget}
		if c.who.Money != nil {
			event.Limit, event.More = c.who.Money()
		}
		c.m.deps.Emit(EventLimit, event)
	case result.Stop == agent.StopMonthBudget:
		outcome = trace.OutcomeLimit
		c.m.deps.Emit(EventLimit, LimitEvent{Turn: turn.number, What: LimitMonth, Provider: c.who.SendsTo})
	case result.Stop == agent.StopMaxTokens, result.Stop == agent.StopMaxTurns:
		outcome = trace.OutcomePartial
	}

	deps := &c.m.deps
	if err := deps.Record.SaveAgentTurn(record); err != nil {
		logger.Log.Error("assistant: failed to record a turn", slog.Any("error", err))
	}
	if err := deps.Record.EndRun(turn.by, outcome, 0); err != nil {
		logger.Log.Error("assistant: failed to record the end of a turn", slog.Any("error", err))
	}
	if err := deps.Review.EndTurn(turn.by.Run()); err != nil {
		logger.Log.Error("assistant: failed to record the suggestions of a turn", slog.Any("error", err))
	}
	c.m.sumUp(turn.by.Run())
}

// save writes down one call.
func (c *conversation) save(turn *turnState, action, decision string, pictures int, result string) {
	if err := c.m.deps.Record.SaveAgentAction(turn.by.Run(), action, decision, pictures, result); err != nil {
		logger.Log.Error("assistant: failed to record a tool call", slog.Any("error", err))
	}
}

// grant allows the same amount again of what is used up.
func (c *conversation) grant() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls >= c.maxCall {
		c.maxCall += agent.CallsPerSession
	}
	if c.seen >= c.maxSeen {
		c.maxSeen += agent.PicturesPerSession
	}
	// The limit of money may have been raised, and nothing may follow that
	// would tell it.
	c.tellCost()
}

func (c *conversation) turnOf(run int64) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, ours := c.runs[run]
	return turn, ours
}

// limit tells the window of a limit, once a turn. c.mu must be held.
func (c *conversation) limit(what string, more int) error {
	if !c.turn.told[what] {
		c.turn.told[what] = true
		c.m.deps.Emit(EventLimit, LimitEvent{Turn: c.turn.number, What: what, More: more})
	}
	return actions.Errorf(actions.CodeLimit, "limit reached, tell the person")
}

// Caller implements actions.Scope.
func (c *conversation) Caller() actions.Caller {
	kind := actions.Session
	if c.who.Builtin {
		kind = actions.Builtin
	}
	return actions.Caller{ID: c.who.ID, Kind: kind, Name: c.who.Name}
}

// Check implements actions.Scope. It counts the call.
func (c *conversation) Check(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, err := c.live()
	switch {
	case err != nil:
		return err
	case turn.calls >= agent.CallsPerTurn:
		return c.limit(LimitCalls, agent.CallsPerTurn)
	case c.calls >= c.maxCall:
		return c.limit(LimitCalls, agent.CallsPerSession)
	}
	turn.calls++
	c.calls++
	return nil
}

// Rules implements actions.Scope.
func (c *conversation) Rules(ctx context.Context) ([]permission.Rule, error) {
	var rules []permission.Rule
	if c.m.deps.Rules != nil {
		var err error
		if rules, err = c.m.deps.Rules(ctx); err != nil {
			return nil, err
		}
	}
	if !c.marksDirectly() {
		return rules, nil
	}
	// The switch allows what would ask, and never what is switched off: the
	// first rule for a group counts, so a stored Deny stays in front.
	for i := range rules {
		r := &rules[i]
		if r.Origin == permission.Assistant && r.CallerID == c.who.ID && r.Group == permission.Marks && r.Value == permission.Deny {
			return rules, nil
		}
	}
	allow := permission.Rule{Origin: permission.Assistant, CallerID: c.who.ID, Group: permission.Marks, Value: permission.Allow}
	return append([]permission.Rule{allow}, rules...), nil
}

func (c *conversation) marksDirectly() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.direct
}

// Place implements actions.Scope.
func (c *conversation) Place(context.Context) actions.Place {
	return actions.Place{Folder: c.dir, IDs: c.ids}
}

// Usage implements actions.Scope. An assistant moves and exports nothing by
// itself, so it has used nothing of a day's bounds.
func (c *conversation) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

// Now implements review.Turn.
func (c *conversation) Now(ctx context.Context) (review.Acting, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, err := c.live()
	// The context of a call that ran out of time has ended: what it still brings
	// is not taken, as the caller was told that it failed and may try again.
	if err != nil || ctx.Value(turnKey{}) != turn || ctx.Err() != nil {
		return review.Acting{}, actions.Errorf(actions.CodeRefused, "this turn is over")
	}
	return review.Acting{By: turn.by, Kind: trace.KindAssistant, Ref: c.who.ID, Folder: c.dir, Direct: c.direct}, nil
}

// Mark is the desk's, and tells the window of a limit it reaches.
func (c *conversation) Mark(ctx context.Context, folder string, direct bool, marks []actions.NewMark) (actions.Marked, error) {
	marked, err := c.Desk.Mark(ctx, folder, direct, marks)
	var refusal *actions.Error
	if errors.As(err, &refusal) && refusal.Code == actions.CodeLimit {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.turn != nil {
			return marked, c.limit(LimitSuggestions, review.MarksPerTurn)
		}
	}
	return marked, err
}

// The tool whose step is told apart from other changes.
const markTool = "marks.set"

// Began implements actions.Watcher: it ties the call to the turn, shows it as a
// step, and writes it down when it is over.
func (c *conversation) Began(ctx context.Context, spec actions.Spec, _ string) (context.Context, func(actions.Ended), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, err := c.live()
	if err != nil {
		return nil, nil, err
	}
	if spec.Pictures > 0 && c.seen >= c.maxSeen {
		return nil, nil, c.limit(LimitPictures, agent.PicturesPerSession)
	}
	if err := c.record(turn); err != nil {
		return nil, nil, err
	}
	turn.steps++
	number := turn.steps
	step := StepEvent{Turn: turn.number, ID: strconv.Itoa(turn.number) + "." + strconv.Itoa(number), Action: StepOther}
	switch {
	case spec.Pictures > 0:
		step.Action = StepLook
	case spec.ID == markTool && c.direct:
		step.Action = StepMark
	case spec.ID == markTool:
		step.Action = StepSuggest
	case spec.Effect == actions.Read:
		step.Action = StepRead
	}
	turn.open[number] = openCall{action: spec.ID, step: step}
	c.m.deps.Emit(EventStep, step)

	bound, cancel := context.WithCancel(context.WithValue(ctx, turnKey{}, turn))
	stop := context.AfterFunc(turn.ctx, cancel)
	return bound, func(ended actions.Ended) {
		stop()
		cancel()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.seen += ended.Pictures
		// A call that outlived its turn was written down when the turn ended.
		if _, open := turn.open[number]; !open {
			return
		}
		delete(turn.open, number)
		turn.pictures += ended.Pictures
		step.Done, step.Photos = true, ended.Pictures
		c.m.deps.Emit(EventStep, step)
		c.m.deps.Emit(EventUsage, UsageEvent{Calls: c.calls, MaxCalls: c.maxCall, Pictures: c.seen, MaxPictures: c.maxSeen})
		result := "ok"
		if ended.Failed {
			result = "failed"
		}
		c.save(turn, spec.ID, string(ended.Verdict), ended.Pictures, result)
	}, nil
}

// Text implements agent.Sink.
func (c *conversation) Text(chunk string) { c.text.add(chunk) }

// Thought implements agent.Sink. The window does not show thoughts.
func (c *conversation) Thought(string) {}

// ToolCall implements agent.Sink. The steps the window shows come from the calls
// that reach CullSnap, not from what the program says about itself.
func (c *conversation) ToolCall(agent.ToolCall) {}

// Plan implements agent.Sink. The window does not show plans.
func (c *conversation) Plan([]agent.PlanEntry) {}

// Context implements agent.Sink. A program reports what the conversation has
// cost so far; the turn's part is the difference.
func (c *conversation) Context(usage agent.ContextUsage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if usage.Cost == nil || c.turn == nil {
		return
	}
	spent := *usage.Cost - c.cost
	if spent < 0 { // a new program counts from nothing
		spent = *usage.Cost
	}
	c.cost = *usage.Cost
	c.total += spent
	c.tellCost()
	if c.turn.cost != nil {
		spent += *c.turn.cost
	}
	c.turn.cost, c.turn.currency = &spent, usage.CostCurrency
}

// Refused implements agent.Sink. What the program wanted to do is in its own
// words, and stays out of what the window is told.
func (c *conversation) Refused(string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turn != nil {
		c.m.deps.Emit(EventRefused, TurnEvent{Turn: c.turn.number})
	}
}

// tellCost tells the window what CullSnap's own assistant has cost, where it is
// counted in money. c.mu must be held.
func (c *conversation) tellCost() {
	if c.who.Money == nil {
		return
	}
	if limit, _ := c.who.Money(); limit > 0 {
		// The small part keeps 12 cents from becoming 13 by rounding errors.
		spent := int(math.Ceil(c.total*100 - 1e-6))
		c.m.deps.Emit(EventCost, CostEvent{Spent: spent, Limit: limit})
	}
}

// Quoted implements actions.Quoter.
func (c *conversation) Quoted(text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return utf8.RuneCountInString(text) > 1 && slices.ContainsFunc(c.said, func(said string) bool {
		return strings.Contains(said, text)
	})
}
