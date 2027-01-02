package ownkey

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pictureTokens = 1000

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ownkey")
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

// step is one answer of the fake model.
type step struct {
	response llm.ChatResponse
	err      error
	during   func()
}

type model struct {
	t     *testing.T
	steps []step
	asked []llm.ChatRequest
}

func (m *model) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	require.NoError(m.t, req.Check(), "a conversation that a provider would refuse")
	kept := req
	kept.Messages = append([]llm.Message(nil), req.Messages...)
	m.asked = append(m.asked, kept)
	require.NotEmpty(m.t, m.steps, "one request too many")
	s := m.steps[0]
	m.steps = m.steps[1:]
	if s.during != nil {
		s.during()
	}
	return s.response, s.err
}

func used(in, out int64) llm.Usage { return llm.Usage{Input: in, Output: out, Known: true} }

func says(text string) step {
	return step{response: llm.ChatResponse{Text: text, Finish: llm.FinishDone, Usage: used(100, 20)}}
}

func calls(names ...string) step {
	response := llm.ChatResponse{Finish: llm.FinishTools, Usage: used(100, 20), Extra: []byte(`"sealed"`)}
	for i, name := range names {
		response.Calls = append(response.Calls, llm.ToolCall{
			ID: name + string(rune('a'+i)), Name: name, Arguments: []byte(`{}`),
		})
	}
	return step{response: response}
}

type scope struct{ ids *actions.IDs }

func (scope) Caller() actions.Caller {
	return actions.Caller{ID: "own", Kind: actions.Builtin, Name: "CullSnap's assistant"}
}
func (scope) Check(context.Context) error                      { return nil }
func (scope) Rules(context.Context) ([]permission.Rule, error) { return nil, nil }
func (s scope) Place(context.Context) actions.Place            { return actions.Place{IDs: s.ids} }
func (scope) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

type none struct{}

type seen struct {
	Said string `json:"said" sees:"-"`
}

func (seen) Pictures() []actions.Image {
	return []actions.Image{{MIMEType: "image/jpeg", Data: []byte("jpeg")}}
}

type sink struct {
	texts []string
	cost  float64
}

func (s *sink) Text(t string)         { s.texts = append(s.texts, t) }
func (*sink) Thought(string)          {}
func (*sink) ToolCall(agent.ToolCall) {}
func (*sink) Plan([]agent.PlanEntry)  {}
func (*sink) Refused(string)          {}
func (s *sink) Context(u agent.ContextUsage) {
	if u.Cost != nil {
		s.cost = *u.Cost
	}
}

type fixture struct {
	model *model
	sink  *sink
	store *storage.SQLiteStore
	talk  *conversation
	ran   int
}

// price is a dollar for a million tokens, either way.
func price() budget.Price {
	return budget.Price{Input: 1000, Output: 1000, Known: true}
}

func setup(t *testing.T, limit budget.Money, steps ...step) *fixture {
	t.Helper()
	f := &fixture{model: &model{t: t, steps: steps}, sink: &sink{}}
	var err error
	f.store, err = storage.NewSQLiteStore(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.store.Close() })

	open := actions.Open(
		actions.ForAssistants(permission.Allow, permission.Allow),
		actions.ForConnections(permission.Allow, permission.Allow))
	list, err := actions.NewList(actions.Define(actions.Spec{
		ID: "photo.view", Title: "Look", Description: "Looks.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone, Exposure: open,
	}, func(context.Context, *actions.Call, none) (seen, error) {
		f.ran++
		return seen{Said: "a photo"}, nil
	}))
	require.NoError(t, err)

	run, err := budget.NewRun(f.store,
		budget.Entry{RunID: "c1", ProviderID: "p1", ProviderName: "Fake", Model: "m"},
		price(), func() (budget.Limits, error) { return budget.Limits{RunCost: limit}, nil })
	require.NoError(t, err)
	runner, err := New(Config{
		Chatter: f.model, Model: "m", PictureTokens: pictureTokens, Price: price(),
		Run: run, Tools: list, Scope: scope{ids: actions.NewIDs()},
	})
	require.NoError(t, err)
	talk, err := runner.Start(context.Background(), agent.Launch{}, agent.Tools{}, f.sink)
	require.NoError(t, err)
	f.talk = talk.(*conversation)
	t.Cleanup(func() { assert.NoError(t, talk.Close(context.Background())) })
	return f
}

func (f *fixture) ask(t *testing.T, text string) (agent.Turn, error) {
	t.Helper()
	return f.talk.Prompt(context.Background(), []agent.Block{{Text: text}})
}

func TestTurnRunsTheToolsAndAnswers(t *testing.T) {
	f := setup(t, budget.USD, calls("photo_view"), says("It is sharp."))
	turn, err := f.ask(t, "Look at it")
	require.NoError(t, err)

	assert.Equal(t, agent.StopEndTurn, turn.Stop)
	assert.Equal(t, int64(240), turn.Usage.Total)
	assert.Equal(t, []string{"It is sharp."}, f.sink.texts)
	assert.Equal(t, 1, f.ran)
	assert.InDelta(t, 0.00024, f.sink.cost, 1e-9)
	require.Len(t, f.model.asked, 2)
	require.Len(t, f.model.asked[0].Tools, 1)
	result := f.model.asked[1].Messages[2]
	assert.Equal(t, llm.RoleTool, result.Role)
	assert.Contains(t, result.Text, "a photo")
	assert.Len(t, result.Pictures, 1)
}

func TestWhatIsNotRun(t *testing.T) {
	cut := calls("photo_view")
	cut.response.Finish = llm.FinishLength
	tests := []struct {
		name  string
		steps []step
		stop  agent.StopReason
	}{
		{"a tool that was not offered", []step{calls("photo_delete"), says("ok")}, agent.StopEndTurn},
		{"a call of an answer that was cut off", []step{cut}, agent.StopMaxTokens},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setup(t, budget.USD, tt.steps...)
			turn, err := f.ask(t, "go")
			require.NoError(t, err)
			assert.Equal(t, tt.stop, turn.Stop)
			assert.Zero(t, f.ran)
			// The conversation still holds together.
			f.model.steps = []step{says("fine")}
			_, err = f.ask(t, "again")
			require.NoError(t, err)
		})
	}
}

func TestTurnEndsAfterTooManyRequests(t *testing.T) {
	var steps []step
	for range maxRequests {
		steps = append(steps, calls("photo_view"))
	}
	f := setup(t, 100*budget.USD, steps...)
	turn, err := f.ask(t, "go")
	require.NoError(t, err)
	assert.Equal(t, agent.StopMaxTurns, turn.Stop)
}

func TestLimitPausesTheTurnAndTheConversationGoesOn(t *testing.T) {
	// The first request fits in 1.2 cents. It is billed 5000 tokens, so the next
	// one, which holds those and maxOutput, does not.
	first := calls("photo_view")
	first.response.Usage = used(5000, 20)
	f := setup(t, 12*budget.USD/1000, first)
	turn, err := f.ask(t, "go")
	require.NoError(t, err)
	assert.Equal(t, agent.StopBudget, turn.Stop)
	assert.Len(t, f.model.asked, 1, "nothing is sent beyond the limit")
}

func TestStop(t *testing.T) {
	first := calls("photo_view")
	f := setup(t, budget.USD, first)
	f.model.steps[0].during = f.talk.Cancel
	turn, err := f.ask(t, "go")
	require.NoError(t, err)
	assert.Equal(t, agent.StopCancelled, turn.Stop)
	assert.Zero(t, f.ran)

	f.model.steps = []step{says("fine")}
	turn, err = f.ask(t, "again")
	require.NoError(t, err)
	assert.Equal(t, agent.StopEndTurn, turn.Stop)
}

func TestFailures(t *testing.T) {
	failed := func(kind llm.Kind, billed llm.Billed) step {
		return step{err: &llm.Error{Kind: kind, Billed: billed}}
	}
	tests := []struct {
		name  string
		steps []step
		want  string
		cost  bool
	}{
		{"a refused key", []step{failed(llm.Auth, llm.BilledNo)}, "refused the key", false},
		{"nothing was sent", []step{{err: assert.AnError}}, "could not answer", false},
		{"an unreadable answer", []step{
			failed(llm.BadAnswer, llm.BilledMaybe),
			failed(llm.BadAnswer, llm.BilledMaybe),
			failed(llm.BadAnswer, llm.BilledMaybe),
		}, "could not be read", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setup(t, budget.USD, tt.steps...)
			_, err := f.ask(t, "go")
			var failure *Failure
			require.ErrorAs(t, err, &failure)
			assert.Contains(t, failure.Reason, tt.want)
			assert.Equal(t, tt.cost, f.talk.config.Run.Spent().Cost > 0)
			// What a failed request may have cost is told too.
			assert.InDelta(t, float64(f.talk.config.Run.Spent().Cost)/float64(budget.USD), f.sink.cost, 1e-12)
			assert.Empty(t, f.talk.messages, "a message without an answer is not kept")
		})
	}
}

func TestShorten(t *testing.T) {
	f := setup(t, budget.USD)
	c := f.talk
	c.messages = []llm.Message{{Role: llm.RoleUser, Text: "Which is sharpest? " + strings.Repeat("x", 4000)}}
	for i := range 20 {
		id := string(rune('a' + i))
		c.messages = append(c.messages,
			llm.Message{Role: llm.RoleAssistant, Extra: []byte(`1`), Calls: []llm.ToolCall{{ID: id, Name: "photo_view", Arguments: []byte(`{}`)}}},
			llm.Message{Role: llm.RoleTool, CallID: id, Pictures: [][]byte{[]byte("jpeg")}})
	}
	request := llm.ChatRequest{Model: "m", MaxOutput: 1}

	c.shorten(nil, c.bound(nil)-1)
	request.Messages = c.messages
	require.NoError(t, request.Check())
	assert.Len(t, c.messages, 41, "pictures go first")
	assert.Empty(t, c.messages[2].Pictures)
	assert.NotEmpty(t, c.messages[40].Pictures, "the newest stay")
	for _, m := range c.messages {
		assert.Empty(t, m.Extra)
	}

	c.shorten(nil, 0)
	request.Messages = c.messages
	require.NoError(t, request.Check())
	assert.Len(t, c.messages, 7)
	assert.Contains(t, c.messages[0].Text, "You had called photo_view 17 times.")
	assert.Contains(t, c.messages[0].Text, "Which is sharpest?")
}

func TestBoundCountsFromWhatWasBilled(t *testing.T) {
	c := setup(t, budget.USD).talk
	c.messages = []llm.Message{{Role: llm.RoleUser, Text: "hello"}}
	all := c.bound(nil)
	c.billed, c.counted = 50, 1
	assert.Equal(t, int64(50), c.bound(nil))
	c.messages = append(c.messages, llm.Message{Role: llm.RoleUser, Text: "four", Pictures: [][]byte{nil}})
	assert.Equal(t, int64(50+4+messageBytes+pictureTokens+pictureTokens/4), c.bound(nil))
	assert.Greater(t, all, int64(len(instructions)))
}

func TestWhatTheModelIsToldOfACallNotRun(t *testing.T) {
	refused := calls("photo_view")
	refused.response.Calls[0].Refused = "The arguments can't be used."
	for want, first := range map[string]step{
		"There is no such tool.":       calls("photo_delete"),
		"The arguments can't be used.": refused,
	} {
		f := setup(t, budget.USD, first, says("ok"))
		_, err := f.ask(t, "go")
		require.NoError(t, err)
		assert.Zero(t, f.ran)
		assert.Equal(t, want, f.model.asked[1].Messages[2].Text)
	}
}

func TestARefusedConversationGoesBack(t *testing.T) {
	for _, kind := range []llm.Kind{llm.BadRequest, llm.TooLarge} {
		bad := step{err: &llm.Error{Kind: kind, Billed: llm.BilledNo}}
		steps := []step{says("hello"), calls("photo_view"), bad}
		if kind == llm.TooLarge {
			steps = append(steps, bad) // shortened and tried once more
		}
		f := setup(t, budget.USD, steps...)
		_, err := f.ask(t, "first")
		require.NoError(t, err)
		_, err = f.ask(t, "second")
		var failure *Failure
		require.ErrorAs(t, err, &failure)
		assert.Empty(t, f.model.steps, "every step was asked for")

		f.model.steps = []step{says("fine")}
		_, err = f.ask(t, "third")
		require.NoError(t, err)
		sent := f.model.asked[len(f.model.asked)-1].Messages
		require.Len(t, sent, 3, "the first turn and the new message")
		assert.Equal(t, "third", sent[2].Text)
	}
}

func TestTooLargeIsShortenedOnce(t *testing.T) {
	f := setup(t, budget.USD, step{err: &llm.Error{Kind: llm.TooLarge, Billed: llm.BilledNo}}, says("fine"))
	_, err := f.ask(t, "go")
	require.NoError(t, err)
	assert.Len(t, f.model.asked, 2)
}

func TestTheCostThatTheProviderTellsCounts(t *testing.T) {
	told := says("ok")
	told.response.Usage.Cost, told.response.Usage.HasCost = budget.USD/10, true
	f := setup(t, budget.USD, told)
	_, err := f.ask(t, "go")
	require.NoError(t, err)
	assert.Equal(t, budget.USD/10, f.talk.config.Run.Spent().Cost)
}

func TestACallIDIsNotUsedTwice(t *testing.T) {
	f := setup(t, budget.USD, calls("photo_view"), calls("photo_view"), says("ok"))
	_, err := f.ask(t, "go")
	require.NoError(t, err)
	sent := f.model.asked[2].Messages
	require.Len(t, sent, 5)
	assert.NotEqual(t, sent[1].Calls[0].ID, sent[3].Calls[0].ID)
	assert.Equal(t, sent[3].Calls[0].ID, sent[4].CallID)
	assert.Empty(t, sent[3].Extra)
	assert.NotEmpty(t, sent[1].Extra)
}

func TestShorteningNeverPartsACallFromItsResult(t *testing.T) {
	c := setup(t, budget.USD).talk
	c.messages = []llm.Message{{Role: llm.RoleUser, Text: "go"}}
	for i := range 5 {
		a, b := string(rune('a'+i)), string(rune('A'+i))
		c.messages = append(c.messages,
			llm.Message{Role: llm.RoleAssistant, Calls: []llm.ToolCall{{ID: a, Name: "photo_view"}, {ID: b, Name: "photo_view"}}},
			llm.Message{Role: llm.RoleTool, CallID: a}, llm.Message{Role: llm.RoleTool, CallID: b})
	}
	c.messages = append(c.messages, llm.Message{Role: llm.RoleUser, Text: "and"})
	c.shorten(nil, 0)
	require.NoError(t, llm.ChatRequest{Model: "m", MaxOutput: 1, Messages: c.messages}.Check())
}
