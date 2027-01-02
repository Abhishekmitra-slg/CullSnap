package assistant

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/review"
	"cullsnap/internal/storage"
	"cullsnap/internal/suggest"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "assistant-test")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// program stands in for an agent's program. What a turn does is script.
type program struct {
	sink   agent.Sink
	runner *runner // whose script of the moment each turn runs

	once   sync.Once
	done   chan struct{}
	cancel chan struct{}
}

func (p *program) Prompt(ctx context.Context, _ []agent.Block) (agent.Turn, error) {
	return p.runner.script(ctx, p)
}

func (p *program) Cancel()                                { close(p.cancel) }
func (p *program) Models() ([]agent.Model, string)        { return []agent.Model{{ID: "fast"}}, "fast" }
func (p *program) SetModel(context.Context, string) error { return nil }
func (p *program) Done() <-chan struct{}                  { return p.done }
func (p *program) Err() *agent.EndedError                 { return nil }
func (p *program) Close(context.Context) error {
	p.once.Do(func() { close(p.done) })
	return nil
}

type runner struct {
	script func(ctx context.Context, p *program) (agent.Turn, error)
	err    error
}

func (r *runner) Start(_ context.Context, _ agent.Launch, _ agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &program{sink: sink, runner: r, done: make(chan struct{}), cancel: make(chan struct{})}, nil
}

type event struct {
	name    string
	payload any
}

type fixture struct {
	m        *Manager
	store    *storage.SQLiteStore
	runner   *runner
	list     *actions.List
	folder   string
	photo    string
	released int

	mu     sync.Mutex
	events []event
}

type none struct{}

type answer struct {
	Status string `json:"status" sees:"-"`
}

// tools are a tool that looks at one picture and one that suggests a pick.
func tools(t *testing.T, photo string) *actions.List {
	t.Helper()
	open := actions.Open(
		actions.ForAssistants(permission.Allow, permission.Allow),
		actions.ForConnections(permission.Allow, permission.Allow))
	list, err := actions.NewList(
		actions.Define(actions.Spec{
			ID: "photo.view", Title: "Look", Description: "Looks.", Effect: actions.Read, Pictures: 4,
			Group: permission.Lists, Folder: actions.AnyFolder, Undo: actions.UndoNone, Exposure: open,
		}, func(context.Context, *actions.Call, none) (answer, error) { return answer{}, nil }),
		actions.Define(actions.Spec{
			ID: "marks.set", Title: "Mark", Description: "Marks.", Effect: actions.Mark,
			Group: permission.Marks, Folder: actions.AnyFolder, Undo: actions.UndoHistory,
			Exposure: actions.Open(
				actions.ForAssistants(permission.Ask, permission.Allow),
				actions.ForConnections(permission.Ask, permission.Ask)),
		}, func(ctx context.Context, c *actions.Call, _ none) (answer, error) {
			desk, ok := c.Scope.(actions.Desk)
			if !ok {
				return answer{}, errors.New("no desk")
			}
			_, err := desk.Mark(ctx, c.Folder, c.Decision.Verdict == permission.Run,
				[]actions.NewMark{{Files: []string{photo}, Flag: actions.FlagPicked}})
			return answer{}, err
		}),
	)
	require.NoError(t, err)
	return list
}

type window struct{ f *fixture }

func (w window) ShownFolder() string                         { return w.f.folder }
func (w window) Offered(run int64, _ string, files []string) { w.f.m.Offered(run, files) }
func (w window) Suggested(run int64)                         { w.f.m.Suggested(run) }
func (w window) Asked(string, int64)                         {}
func (w window) Marked(int64, string, []suggest.Change)      {}

func setup(t *testing.T) *fixture {
	t.Helper()
	store, err := storage.NewSQLiteStore(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	// A socket's path has to be short.
	runtimeDir, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(runtimeDir) })

	f := &fixture{store: store, runner: &runner{}, folder: t.TempDir()}
	f.photo = filepath.Join(f.folder, "a.jpg")
	require.NoError(t, os.WriteFile(f.photo, []byte("photo"), 0o600))
	f.list = tools(t, f.photo)
	service := review.New(store, window{f})
	f.m = New(Deps{
		Tools: f.list, Review: service, Record: store,
		Prepare: func(context.Context, string, string) (Prepared, error) {
			return Prepared{Runner: f.runner, Release: func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.released++
			}}, nil
		},
		Emit: func(name string, payload any) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.events = append(f.events, event{name, payload})
		},
		RuntimeDir: runtimeDir, Program: "cullsnap", Version: "1",
	})
	t.Cleanup(func() { assert.NoError(t, f.m.Close(context.Background())) })
	require.NoError(t, f.m.Start(context.Background(), Assistant{ID: "claude", Name: "Claude"}, f.folder))
	return f
}

// of returns the payloads of one event.
func of[T any](f *fixture, name string) (found []T) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.events {
		if payload, ok := e.payload.(T); ok && e.name == name {
			found = append(found, payload)
		}
	}
	return found
}

// call runs a tool as the program's bridge would.
func (f *fixture) call(p *program, tool string) error {
	scope, ok := p.sink.(actions.Scope)
	if !ok {
		return errors.New("the sink is no scope")
	}
	_, err := f.list.Invoke(context.Background(), scope, tool, nil)
	return err
}

func (f *fixture) ask(t *testing.T) agent.Turn {
	t.Helper()
	turn, err := f.m.Ask(context.Background(), []agent.Block{{Text: "Which is sharpest?"}})
	require.NoError(t, err)
	return turn
}

// script sets what the turns of the next program do.
func (f *fixture) script(run func(p *program)) {
	f.runner.script = func(_ context.Context, p *program) (agent.Turn, error) {
		run(p)
		return agent.Turn{Stop: agent.StopEndTurn}, nil
	}
}

func refusal(err error) actions.Code {
	var refused *actions.Error
	if errors.As(err, &refused) {
		return refused.Code
	}
	return ""
}

func TestATurn(t *testing.T) {
	f := setup(t)
	var during *program
	cost := 0.25
	f.runner.script = func(_ context.Context, p *program) (agent.Turn, error) {
		during = p
		p.sink.Text("The first ")
		p.sink.Text("one.")
		p.sink.Thought("hm")
		p.sink.ToolCall(agent.ToolCall{})
		p.sink.Plan(nil)
		p.sink.Refused("run rm -rf")
		p.sink.Context(agent.ContextUsage{Cost: &cost, CostCurrency: "USD"})
		assert.NoError(t, f.call(p, "photo_view"))
		assert.NoError(t, f.call(p, "marks_set"))
		_, err := f.m.Ask(context.Background(), nil)
		assert.ErrorIs(t, err, ErrBusy)
		return agent.Turn{Stop: agent.StopEndTurn, Usage: &agent.Usage{Input: 10, Output: 2, Total: 12}}, nil
	}
	f.ask(t)

	var said strings.Builder
	for _, text := range of[TextEvent](f, EventText) {
		assert.Equal(t, 1, text.Turn)
		said.WriteString(text.Text)
	}
	assert.Equal(t, "The first one.", said.String())
	assert.Equal(t, []StepEvent{
		{Turn: 1, ID: "1.1", Action: StepLook},
		{Turn: 1, ID: "1.1", Action: StepLook, Done: true},
		{Turn: 1, ID: "1.2", Action: StepSuggest},
		{Turn: 1, ID: "1.2", Action: StepSuggest, Done: true},
	}, of[StepEvent](f, EventStep))
	proposals := of[ProposalEvent](f, EventProposal)
	require.Len(t, proposals, 1)
	assert.Equal(t, ProposalEvent{Turn: 1, Run: proposals[0].Run, Picks: 1, State: "open"}, proposals[0])
	assert.Len(t, of[TurnEvent](f, EventRefused), 1)
	assert.Equal(t, "working", of[StateEvent](f, EventState)[1].State)
	usage := of[UsageEvent](f, EventUsage)
	assert.Equal(t, UsageEvent{Calls: 2, MaxCalls: agent.CallsPerSession, MaxPictures: agent.PicturesPerSession}, usage[len(usage)-1])

	selected, err := f.store.GetSelections(f.folder)
	require.NoError(t, err)
	assert.Empty(t, selected, "a suggestion marks nothing")
	history, err := f.store.AIHistory(f.photo, 0, 10)
	require.NoError(t, err)
	require.NotEmpty(t, history)

	// Between turns nothing of the program's reaches a tool.
	assert.Equal(t, actions.CodeRefused, refusal(f.call(during, "photo_view")))
	during.sink.Refused("late")
	during.sink.Context(agent.ContextUsage{Cost: &cost})
	assert.Len(t, of[TurnEvent](f, EventRefused), 1)

	models, current := f.m.Models()
	assert.Len(t, models, 1)
	assert.Equal(t, "fast", current)
	require.NoError(t, f.m.SetModel(context.Background(), "claude", "fast"))
	require.ErrorIs(t, f.m.SetModel(context.Background(), "codex", "fast"), ErrNoSession, "another assistant's")
	assert.Equal(t, f.folder, f.m.Folder())
	require.NoError(t, f.m.Stop(context.Background()))
	assert.Equal(t, 1, f.released)
	assert.Empty(t, f.m.Folder())
}

func TestLimitsAreSaidAndCanBeGrantedAgain(t *testing.T) {
	f := setup(t)
	f.script(func(p *program) {
		for range agent.CallsPerTurn {
			if !assert.NoError(t, f.call(p, "photo_view")) {
				return
			}
		}
		assert.Equal(t, actions.CodeLimit, refusal(f.call(p, "photo_view")))
		assert.Equal(t, actions.CodeLimit, refusal(f.call(p, "photo_view")))
	})
	f.ask(t)
	assert.Equal(t, []LimitEvent{{Turn: 1, What: LimitCalls, More: agent.CallsPerTurn}}, of[LimitEvent](f, EventLimit))

	// The limit of the conversation, and of its pictures.
	c := f.m.conversation()
	c.maxCall, c.seen = c.calls, agent.PicturesPerSession
	f.script(func(p *program) {
		assert.Equal(t, actions.CodeLimit, refusal(f.call(p, "photo_view")))
	})
	f.ask(t)
	f.script(func(p *program) { assert.NoError(t, f.call(p, "photo_view"), "granted again") })
	_, err := f.m.Continue(context.Background())
	require.NoError(t, err)
	assert.Equal(t, agent.PicturesPerSession*2, c.maxSeen)
	assert.Greater(t, c.maxCall, c.calls)

	c.seen = c.maxSeen
	f.script(func(p *program) {
		assert.Equal(t, actions.CodeLimit, refusal(f.call(p, "photo_view")))
		assert.NoError(t, f.call(p, "marks_set"), "only pictures are used up")
	})
	f.ask(t)
	last := of[LimitEvent](f, EventLimit)
	assert.Equal(t, LimitPictures, last[len(last)-1].What)
}

func TestHowATurnEnds(t *testing.T) {
	f := setup(t)
	outcome := func() string {
		runs := of[StateEvent](f, EventState)
		return runs[len(runs)-1].State
	}
	f.runner.err = &agent.SignInError{}
	_, err := f.m.Ask(context.Background(), nil)
	var signIn *agent.SignInError
	require.ErrorAs(t, err, &signIn)
	assert.Equal(t, "signin", outcome())
	require.Error(t, f.m.SignIn(context.Background(), "browser"))
	assert.Equal(t, 2, f.released, "what was made for a program that did not start is freed")

	f.runner.err = nil
	f.script(func(*program) {})
	require.NoError(t, f.m.SignIn(context.Background(), "browser"))
	f.runner.script = func(context.Context, *program) (agent.Turn, error) {
		return agent.Turn{Stop: agent.StopTurnLimit}, nil
	}
	f.ask(t)
	assert.Equal(t, LimitTime, of[LimitEvent](f, EventLimit)[0].What)
}

func TestStopDuringATurn(t *testing.T) {
	f := setup(t)
	working := make(chan struct{})
	f.runner.script = func(ctx context.Context, p *program) (agent.Turn, error) {
		close(working)
		select {
		case <-p.cancel:
		case <-ctx.Done():
		}
		return agent.Turn{Stop: agent.StopCancelled}, nil
	}
	over := make(chan agent.Turn, 1)
	go func() {
		turn, _ := f.m.Ask(context.Background(), nil)
		over <- turn
	}()
	<-working
	id, err := f.m.deps.Review.Requests().Add(review.NewRequest{Caller: "claude", Detail: review.Detail{Kind: "move"}})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, f.m.Close(ctx))
	assert.Equal(t, agent.StopCancelled, (<-over).Stop)
	request, err := f.m.deps.Review.Requests().Wait(context.Background(), "claude", id, 0)
	require.NoError(t, err)
	assert.Equal(t, actions.RequestClosed, request.State)
	require.ErrorIs(t, f.m.Start(context.Background(), Assistant{ID: "claude"}, f.folder), ErrClosed)
	_, err = f.m.Ask(context.Background(), nil)
	require.ErrorIs(t, err, ErrNoSession)
}

func TestWithoutAConversation(t *testing.T) {
	m := New(Deps{})
	_, err := m.Ask(context.Background(), nil)
	require.ErrorIs(t, err, ErrNoSession)
	_, err = m.Continue(context.Background())
	require.ErrorIs(t, err, ErrNoSession)
	require.ErrorIs(t, m.SignIn(context.Background(), ""), ErrNoSession)
	require.ErrorIs(t, m.SetModel(context.Background(), "claude", ""), ErrNoSession)
	m.Cancel()
	m.Suggested(1)
	assert.False(t, m.Offered(1, nil))
	models, _ := m.Models()
	assert.Empty(t, models)
	assert.Empty(t, m.Folder())
	require.NoError(t, m.Stop(context.Background()))
}

func TestSummary(t *testing.T) {
	row := func(state, status string) review.Row {
		return review.Row{State: state, Status: status, SetFlag: true, FlagTo: "reject", SetStars: true}
	}
	tests := []struct {
		name string
		rows []review.Row
		want ProposalEvent
	}{
		{
			"open",
			[]review.Row{row("open", review.StatusYours), row("open", review.StatusChanged), row("open", review.StatusDone)},
			ProposalEvent{Rejects: 1, Ratings: 1, Yours: 1, Changed: 1, State: "open"},
		},
		{"applied", []review.Row{row("applied", ""), row("replaced", "")}, ProposalEvent{Applied: 1, State: "applied"}},
		{"dismissed", []review.Row{row("dismissed", "")}, ProposalEvent{State: "dismissed"}},
		{
			"only rows marked otherwise since",
			[]review.Row{row("open", review.StatusChanged)},
			ProposalEvent{Changed: 1, State: "open"},
		},
		{"nothing left", []review.Row{row("open", review.StatusGone)}, ProposalEvent{State: "outdated"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.Turn = 3
			assert.Equal(t, tt.want, summary(3, &review.Proposal{Rows: tt.rows}))
		})
	}
}

var _ Record = (*storage.SQLiteStore)(nil)

// slowMarking is a list whose marks.set returns only when released.
func (f *fixture) slowMarking(t *testing.T) (list *actions.List, began, release chan struct{}, returned chan error) {
	t.Helper()
	began, release, returned = make(chan struct{}), make(chan struct{}), make(chan error, 1)
	list, err := actions.NewList(actions.Define(actions.Spec{
		ID: "marks.set", Title: "Mark", Description: "Marks.", Effect: actions.Mark,
		Group: permission.Marks, Folder: actions.AnyFolder, Undo: actions.UndoHistory,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Ask, permission.Ask),
			actions.ForConnections(permission.Ask, permission.Ask)),
	}, func(ctx context.Context, c *actions.Call, _ none) (answer, error) {
		close(began)
		<-release
		desk, ok := c.Scope.(actions.Desk)
		if !ok {
			return answer{}, errors.New("no desk")
		}
		// A handler that does not look at its context must still be refused.
		_, err := desk.Mark(context.WithoutCancel(ctx), c.Folder, false,
			[]actions.NewMark{{Files: []string{f.photo}, Flag: actions.FlagPicked}})
		return answer{}, err
	}))
	require.NoError(t, err)
	return list, began, release, returned
}

// leaveBehind starts a slow call in a turn and ends the turn before it returns.
func (f *fixture) leaveBehind(t *testing.T) (release chan struct{}, returned chan error) {
	t.Helper()
	list, began, release, returned := f.slowMarking(t)
	f.script(func(p *program) {
		scope, ok := p.sink.(actions.Scope)
		assert.True(t, ok)
		go func() {
			_, err := list.Invoke(context.Background(), scope, "marks_set", nil)
			returned <- err
		}()
		<-began
	})
	f.ask(t)
	return release, returned
}

func (f *fixture) calls(t *testing.T) []UsageEvent {
	t.Helper()
	return of[UsageEvent](f, EventUsage)
}

func TestACallOfAnEarlierTurnSuggestsNothing(t *testing.T) {
	f := setup(t)
	release, returned := f.leaveBehind(t)
	steps := of[StepEvent](f, EventStep)
	require.Len(t, steps, 2, "the step is closed with its turn")
	assert.True(t, steps[1].Done)

	f.script(func(*program) {
		close(release)
		assert.Equal(t, actions.CodeRefused, refusal(<-returned))
	})
	f.ask(t)
	assert.Empty(t, of[ProposalEvent](f, EventProposal))
	assert.Len(t, of[StepEvent](f, EventStep), 2)
	assert.Empty(t, f.calls(t))
}

func TestACallThatReturnsLaterSaysNothingToANewConversation(t *testing.T) {
	f := setup(t)
	release, returned := f.leaveBehind(t)
	require.NoError(t, f.m.Start(context.Background(), Assistant{ID: "claude"}, f.folder))
	f.mu.Lock()
	f.events = nil
	f.mu.Unlock()
	close(release)
	require.Error(t, <-returned)
	assert.Empty(t, of[StepEvent](f, EventStep))
	assert.Empty(t, f.calls(t))

	// Turns are numbered over all conversations.
	f.script(func(p *program) { p.sink.Text("new") })
	f.ask(t)
	assert.Equal(t, 2, of[TextEvent](f, EventText)[0].Turn)
}

func TestStoppingRefusesTheToolsAtOnce(t *testing.T) {
	stops := map[string]func(f *fixture){
		"cancel": func(f *fixture) { f.m.Cancel() },
		"stop": func(f *fixture) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			_ = f.m.Stop(ctx)
		},
		"close": func(f *fixture) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			_ = f.m.Close(ctx)
		},
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.script(func(p *program) {
				stop(f)
				assert.Equal(t, actions.CodeRefused, refusal(f.call(p, "marks_set")))
			})
			_, _ = f.m.Ask(context.Background(), nil)
		})
	}
}

// slowClose is a program that takes its time to end.
type slowClose struct {
	*program
	closing, release chan struct{}
}

func (s *slowClose) Close(ctx context.Context) error {
	close(s.closing)
	<-s.release
	return s.program.Close(ctx)
}

type slowRunner struct{ inner *slowClose }

func (s *slowRunner) Start(ctx context.Context, launch agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	s.inner.sink = sink
	return s.inner, nil
}

func TestCloseWaitsForAStopThatEndsTheProgram(t *testing.T) {
	f := setup(t)
	slow := &slowClose{
		program: &program{runner: f.runner, done: make(chan struct{}), cancel: make(chan struct{})},
		closing: make(chan struct{}), release: make(chan struct{}),
	}
	f.m.deps.Prepare = func(context.Context, string, string) (Prepared, error) {
		return Prepared{Runner: &slowRunner{slow}}, nil
	}
	f.script(func(*program) {})
	f.ask(t)
	stopped := make(chan error, 1)
	go func() { stopped <- f.m.Stop(context.Background()) }()
	<-slow.closing

	closed := make(chan struct{})
	go func() {
		assert.NoError(t, f.m.Close(context.Background()))
		close(closed)
	}()
	select {
	case <-closed:
		t.Error("Close returned while the program still runs")
	case <-time.After(200 * time.Millisecond):
	}
	close(slow.release)
	require.NoError(t, <-stopped)
	<-closed
}

func TestTheCostOfANewProgramCountsFromNothing(t *testing.T) {
	f := setup(t)
	spent := func(cost float64) {
		f.script(func(p *program) { p.sink.Context(agent.ContextUsage{Cost: &cost, CostCurrency: "USD"}) })
		f.ask(t)
	}
	spent(0.10)
	c := f.m.conversation()
	_, closeAll, err := c.open(context.Background(), "") // as after a rest
	require.NoError(t, err)
	defer closeAll()
	f.script(func(p *program) {
		more := 0.25
		p.sink.Context(agent.ContextUsage{Cost: &more, CostCurrency: "USD"})
		c.mu.Lock()
		defer c.mu.Unlock()
		assert.InDelta(t, 0.25, *c.turn.cost, 1e-9)
	})
	f.ask(t)
}

func TestTheFirstTurnIsRecordedWithItsModel(t *testing.T) {
	f := setup(t)
	f.script(func(p *program) { assert.NoError(t, f.call(p, "marks_set")) })
	f.ask(t)
	lines, err := f.store.AIHistory(f.photo, 0, 10)
	require.NoError(t, err)
	require.NotEmpty(t, lines)
	assert.Equal(t, "fast", lines[0].Source.Model)
}

func TestAModelsNameIsCutAndCleaned(t *testing.T) {
	assert.Equal(t, "ab", modelName("a\x00\u202eb"))
	assert.Len(t, []rune(modelName(strings.Repeat("ü", 300))), 100)
}

func TestAPanicLeavesNoTurnOpen(t *testing.T) {
	f := setup(t)
	f.script(func(*program) { panic("the program's adapter failed") })
	assert.Panics(t, func() { _, _ = f.m.Ask(context.Background(), nil) })
	_, err := f.m.conversation().Now(context.Background())
	require.Error(t, err)
	f.script(func(*program) {})
	f.ask(t)
}

// callRecord notes how each call was written down.
type callRecord struct {
	Record
	mu      sync.Mutex
	results []string
}

func (r *callRecord) SaveAgentAction(run int64, action, decision string, photos int, result string) error {
	r.mu.Lock()
	r.results = append(r.results, action+" "+result)
	r.mu.Unlock()
	return r.Record.SaveAgentAction(run, action, decision, photos, result)
}

func TestACallStillRunningIsRecordedAsUnfinished(t *testing.T) {
	f := setup(t)
	record := &callRecord{Record: f.m.deps.Record}
	f.m.deps.Record = record
	release, returned := f.leaveBehind(t)
	assert.Equal(t, []string{"marks.set unfinished"}, record.results)
	close(release)
	require.Error(t, <-returned)
	assert.Len(t, record.results, 1, "the late return writes nothing")
}

func TestAStopBeforeTheSessionHasTheTurnSendsNoPrompt(t *testing.T) {
	f := setup(t)
	prompted := false
	f.script(func(*program) { prompted = true })
	f.ask(t)
	prompted = false
	c := f.m.conversation()
	turn, err := c.begin()
	require.NoError(t, err)
	c.halt()
	result, err := c.prompt(context.Background(), turn, nil)
	require.NoError(t, err)
	assert.Equal(t, agent.StopCancelled, result.Stop)
	assert.False(t, prompted)
}

// A call that was answered as out of time must not suggest anything after all.
func TestACallWhoseTimeIsOverActsNoMore(t *testing.T) {
	f := setup(t)
	f.script(func(p *program) {
		watcher, ok := p.sink.(actions.Watcher)
		assert.True(t, ok)
		turn, ok := p.sink.(review.Turn)
		assert.True(t, ok)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		bound, done, err := watcher.Began(ctx, actions.Spec{ID: "marks.set"}, "")
		if !assert.NoError(t, err) {
			return
		}
		defer done(actions.Ended{})
		_, err = turn.Now(bound)
		assert.NoError(t, err)
		cancel()
		_, err = turn.Now(bound)
		assert.Equal(t, actions.CodeRefused, refusal(err))
	})
	f.ask(t)
}

func TestMarkingByItselfIsASwitchOfOneConversation(t *testing.T) {
	f := setup(t)
	f.script(func(p *program) { assert.NoError(t, f.call(p, "marks_set")) })
	picked := func() bool {
		selected, err := f.store.GetSelections(f.folder)
		require.NoError(t, err)
		return len(selected) > 0
	}
	f.ask(t)
	require.False(t, picked(), "off at the start")

	require.NoError(t, f.m.SetDirect(true))
	f.ask(t)
	require.True(t, picked())
	proposals := of[ProposalEvent](f, EventProposal)
	last := proposals[len(proposals)-1]
	assert.Equal(t, "marked", last.State)
	assert.Equal(t, 1, last.Marked)
	assert.Zero(t, last.Picks, "nothing to decide")

	require.NoError(t, f.m.Stop(context.Background()))
	require.ErrorIs(t, f.m.SetDirect(true), ErrNoSession)
	require.NoError(t, f.m.Start(context.Background(), Assistant{ID: "claude", Name: "Claude"}, f.folder))
	assert.False(t, f.m.conversation().marksDirectly())
}

func TestTheSwitchNeverAllowsWhatIsSwitchedOff(t *testing.T) {
	f := setup(t)
	f.m.deps.Rules = func(context.Context) ([]permission.Rule, error) {
		return []permission.Rule{{Origin: permission.Assistant, CallerID: "claude", Group: permission.Marks, Value: permission.Deny}}, nil
	}
	require.NoError(t, f.m.SetDirect(true))
	f.script(func(p *program) { assert.Equal(t, actions.CodeRefused, refusal(f.call(p, "marks_set"))) })
	f.ask(t)
	selected, err := f.store.GetSelections(f.folder)
	require.NoError(t, err)
	assert.Empty(t, selected)
}
