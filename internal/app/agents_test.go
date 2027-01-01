package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/assistant"
	"cullsnap/internal/storage"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// standIn is an assistant's program: its script plays one turn.
type standIn struct {
	mu     sync.Mutex
	sink   agent.Sink
	script func(sink agent.Sink, blocks []agent.Block) error
	done   chan struct{}
	once   sync.Once
	model  string
}

func (p *standIn) Start(_ context.Context, launch agent.Launch, _ agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sink, p.done, p.once, p.model = sink, make(chan struct{}), sync.Once{}, launch.Model
	return p, nil
}

func (p *standIn) Prompt(_ context.Context, blocks []agent.Block) (agent.Turn, error) {
	return agent.Turn{Stop: agent.StopEndTurn}, p.script(p.sink, blocks)
}

func (p *standIn) Cancel() {}
func (p *standIn) Models() ([]agent.Model, string) {
	return []agent.Model{{ID: "small", Name: "Small"}, {ID: "large", Name: "Large"}}, "small"
}

func (p *standIn) SetModel(_ context.Context, id string) error {
	if id != "small" && id != "large" {
		return assert.AnError
	}
	return nil
}
func (p *standIn) Done() <-chan struct{}  { return p.done }
func (p *standIn) Err() *agent.EndedError { return nil }
func (p *standIn) Close(context.Context) error {
	p.once.Do(func() { close(p.done) })
	return nil
}

type assistantApp struct {
	*App
	program *standIn
	dir     string

	mu     sync.Mutex
	events map[string][]any
}

func (f *assistantApp) emitted(name string) []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.events[name]
}

// newAssistantApp has one folder open with two photos, and Codex set up with a
// stand-in for its program.
func newAssistantApp(t *testing.T) *assistantApp {
	t.Helper()
	t.Setenv(agentsSwitch, "1")
	// Short: the socket of the tools lies below it.
	data, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(data) })
	t.Setenv("CULLSNAP_DATA_DIR", data)

	f := &assistantApp{App: photoInfoApp(t), program: &standIn{}, dir: t.TempDir(), events: map[string][]any{}}
	for _, name := range []string{"one.jpg", "two.jpg"} {
		file, err := os.ReadFile(detailsJPEG(t, name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, name), file, 0o600))
	}
	f.work.SetEmitter(func(name string, data ...any) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(data) > 0 {
			f.events[name] = append(f.events[name], data[0])
		}
	})
	f.PathAllowed = func(path string) bool { return strings.HasPrefix(path, f.dir+string(filepath.Separator)) }
	f.agents.shown.Store(f.dir)
	f.agents.runner = f.program
	f.agents.verify = func(context.Context, string) (install.Program, error) {
		return install.Program{Path: filepath.Join(data, "codex")}, nil
	}
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "codex", Source: storage.AgentInstalled, ConsentVersion: agent.ConsentVersion}))
	t.Cleanup(func() { f.closeAssistant(context.Background()) })
	return f
}

// call runs a tool as the program does, and returns its answer.
func (f *assistantApp) call(t *testing.T, sink agent.Sink, tool, arguments string) map[string]any {
	t.Helper()
	list, err := actions.Default(agentLibrary{f.App})
	require.NoError(t, err)
	scope, ok := sink.(actions.Scope)
	require.True(t, ok)
	reply, err := list.Invoke(context.Background(), scope, tool, []byte(arguments))
	require.NoError(t, err)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(reply.JSON, &answer))
	return answer
}

// suggestPicks has the assistant suggest every photo of the folder as a pick.
func (f *assistantApp) suggestPicks(t *testing.T) {
	t.Helper()
	f.program.script = func(sink agent.Sink, _ []agent.Block) error {
		listed := f.call(t, sink, "photos_list", `{}`)
		var marks []string
		for _, row := range listed["photos"].([]any) {
			marks = append(marks, `{"id":"`+row.(map[string]any)["id"].(string)+`","flag":"picked","reason":"sharp"}`)
		}
		f.call(t, sink, "marks_set", `{"photos":[`+strings.Join(marks, ",")+`]}`)
		return nil
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	signIn, err := f.AskAssistant(AssistantPrompt{Text: "Pick the good ones."})
	require.NoError(t, err)
	require.Nil(t, signIn)
}

// applying is the change with which the window applies every row of a proposal.
func applying(t *testing.T, f *assistantApp) []storage.MarkChange {
	t.Helper()
	waiting, err := f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	proposal, err := f.GetProposal(waiting[0].Run)
	require.NoError(t, err)
	var changes []storage.MarkChange
	for i := range proposal.Rows {
		row := &proposal.Rows[i]
		changes = append(changes, storage.MarkChange{
			Path: row.Path, SetFlag: true, FlagFrom: row.Flag, FlagTo: row.FlagTo, Proposal: proposal.Run,
		})
	}
	return changes
}

func TestAssistantSuggestsAndThePersonApplies(t *testing.T) {
	f := newAssistantApp(t)
	f.suggestPicks(t)

	proposals := f.emitted(assistant.EventProposal)
	require.NotEmpty(t, proposals)
	shown := proposals[len(proposals)-1].(assistant.ProposalEvent)
	assert.Equal(t, 2, shown.Picks)
	picks, err := f.store.GetSelections(f.dir)
	require.NoError(t, err)
	assert.Empty(t, picks, "nothing is marked before the person applies")

	changes := applying(t, f)
	require.Len(t, changes, 2)
	calls, err := f.GetAssistantRecord(changes[0].Proposal)
	require.NoError(t, err)
	require.Len(t, calls, 2)
	assert.Equal(t, "marks.set", calls[1].Action)

	// A photo that was replaced since is not the one that was looked at.
	require.NoError(t, os.WriteFile(changes[0].Path, []byte("another photo"), 0o600))
	left, err := f.SetMarks(f.dir, changes)
	require.NoError(t, err)
	assert.Equal(t, []string{changes[0].Path}, left)
	picked, err := f.store.GetSelections(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{changes[1].Path: true}, picked)
}

func TestAssistantSuggestionsCanBeChosenAndDismissed(t *testing.T) {
	f := newAssistantApp(t)
	f.suggestPicks(t)
	changes := applying(t, f)
	run := changes[0].Proposal

	require.NoError(t, f.SetProposalChoices(run, []string{changes[0].Path}, "left_out"))
	proposal, err := f.GetProposal(run)
	require.NoError(t, err)
	assert.Equal(t, "left_out", proposal.Rows[0].Choice)

	require.NoError(t, f.DismissProposal(run))
	waiting, err := f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	assert.Empty(t, waiting)

	// Suggestions of a folder that is not open are not handed out.
	f.PathAllowed = func(string) bool { return false }
	_, err = f.GetProposal(run)
	require.ErrorIs(t, err, errUnknownProposal)
	require.ErrorIs(t, f.DismissProposal(run), errUnknownProposal)
	_, err = f.GetOpenProposals(f.dir)
	require.ErrorIs(t, err, errFolderNotOpen)
	require.ErrorIs(t, f.StartAssistant("codex", f.dir), errFolderNotOpen)
}

func TestAssistantPromptNamesPhotosByID(t *testing.T) {
	f := newAssistantApp(t)
	var got []agent.Block
	f.program.script = func(_ agent.Sink, blocks []agent.Block) error {
		got = blocks
		return nil
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	one := filepath.Join(f.dir, "one.jpg")
	_, err := f.AskAssistant(AssistantPrompt{Text: "This one?", Current: one, Selected: []string{"/elsewhere/secret.jpg"}})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "This one?", got[0].Text)
	assert.Equal(t, "From CullSnap, not from the person. Photo on screen: p1.", got[1].Text)

	_, err = f.AskAssistant(AssistantPrompt{Text: strings.Repeat("a", maxPromptText+1)})
	require.ErrorIs(t, err, errPromptTooLong)
	_, err = f.AskAssistant(AssistantPrompt{Selected: make([]string, maxPromptPhotos+1)})
	require.ErrorIs(t, err, errTooManyPhotos)
}

func TestAssistantNeedsToBeSetUp(t *testing.T) {
	f := newAssistantApp(t)
	require.ErrorIs(t, f.StartAssistant("claude", f.dir), errNotSetUp)
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "codex", Source: storage.AgentInstalled}))
	require.ErrorIs(t, f.StartAssistant("codex", f.dir), errNotSetUp)
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "codex", Source: "custom", ConsentVersion: agent.ConsentVersion}))
	require.ErrorIs(t, f.StartAssistant("codex", f.dir), errNotStartable)
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.ErrorIs(t, err, errNoConversation)
}

// The agreement is looked at again before each start of the program.
func TestAssistantDoesNotStartAfterTheYesWasTakenBack(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "codex", Source: storage.AgentInstalled}))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.ErrorIs(t, err, errNotSetUp)
}

func TestAssistantAsksToSignInAndKeepsTheChosenModel(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error {
		return &agent.SignInError{Methods: []agent.AuthMethod{{ID: "chat-gpt", Name: "ChatGPT"}}}
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	signIn, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)
	require.NotNil(t, signIn)
	assert.Equal(t, []AssistantChoice{{ID: "chat-gpt", Name: "ChatGPT"}}, signIn.Methods)

	require.NoError(t, f.SignInAgent("chat-gpt"))
	models, err := f.GetAssistantModels()
	require.NoError(t, err)
	assert.Len(t, models.Models, 2)
	require.Error(t, f.SetAssistantModel("codex", "huge"))
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "gemini", Source: storage.AgentInstalled, ConsentVersion: agent.ConsentVersion}))
	require.ErrorIs(t, f.SetAssistantModel("gemini", "large"), errNoConversation, "the models are Codex's")
	require.NoError(t, f.SetAssistantModel("codex", "large"))

	require.NoError(t, f.StopAssistant())
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err = f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)
	assert.Equal(t, "large", f.program.model)
}

func TestAssistantEndsWithTheApp(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	f.closeAssistant(context.Background())
	select {
	case <-f.program.done:
	default:
		t.Fatal("the program still runs")
	}
	require.Error(t, f.StartAssistant("codex", f.dir))
}

// Until the window shows assistants, a release allows nothing of them.
func TestAssistantMethodsAreSwitchedOff(t *testing.T) {
	a := photoInfoApp(t)
	t.Setenv(agentsSwitch, "")
	methods := []string{
		"StartAssistant", "StopAssistant", "AskAssistant", "CancelAssistantTurn", "ContinueAssistant", "SignInAgent",
		"GetAssistantModels", "SetAssistantModel", "GetProposal", "GetOpenProposals", "SetProposalChoices",
		"DismissProposal", "GetAssistantRecord",
	}
	for _, name := range methods {
		method := reflect.ValueOf(a).MethodByName(name)
		require.True(t, method.IsValid(), name)
		arguments := make([]reflect.Value, method.Type().NumIn())
		for i := range arguments {
			arguments[i] = reflect.Zero(method.Type().In(i))
		}
		results := method.Call(arguments)
		err, _ := results[len(results)-1].Interface().(error)
		require.ErrorIs(t, err, errAssistantsOff, name)
	}
}
