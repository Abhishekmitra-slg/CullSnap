package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/assistant"
	"cullsnap/internal/media"
	"cullsnap/internal/storage"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	first  bool // the last start was told it is the first
}

func (p *standIn) Start(_ context.Context, launch agent.Launch, _ agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sink, p.done, p.once, p.model, p.first = sink, make(chan struct{}), sync.Once{}, launch.Model, launch.FirstStart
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
	// The checks of main.go, not stand-ins: they look at the disk.
	server := media.NewServer(context.Background(), t.TempDir(), 2, false)
	server.AllowDirectory(f.dir)
	f.PathAllowed, f.FolderAllowed = server.Allowed, server.AllowedFolder
	f.agents.shown.Store(f.dir)
	f.agents.runner = f.program
	f.agents.verify = func(context.Context, string) (install.Program, error) {
		return install.Program{Path: filepath.Join(data, "codex")}, nil
	}
	known, err := f.assistantCatalog()
	require.NoError(t, err)
	codex, ok := known.Agent("codex")
	require.True(t, ok)
	require.NoError(t, f.store.SaveAgent(storage.Agent{
		ID: "codex", Source: storage.AgentInstalled, ConsentVersion: agent.ConsentVersion,
		AgreementVersion: codex.Agreement.Version,
	}))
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
	f.FolderAllowed = func(string) bool { return false }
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
	// One that a later CullSnap found, and this one's catalog does not list.
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "later", Source: storage.AgentFound, ConsentVersion: agent.ConsentVersion}))
	require.ErrorIs(t, f.StartAssistant("later", f.dir), errNotStartable)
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
	require.NoError(t, f.store.SaveAgent(storage.Agent{
		ID: "gemini", Source: storage.AgentInstalled, ConsentVersion: agent.ConsentVersion,
		AgreementVersion: infoTerms(t, f, "gemini"),
	}))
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
		"DismissProposal", "GetAssistantRecord", "GetAgents", "GetAgentAgreement", "InstallAgent", "RemoveAgent",
		"EnableAgent", "FindAgents", "AddFoundAgent", "ChooseCustomAgent", "AddCustomAgent", "GetAgentConsent",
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

// One deleted photo must not hide the suggestions for the others.
func TestAssistantSuggestionsOutliveADeletedPhoto(t *testing.T) {
	f := newAssistantApp(t)
	f.suggestPicks(t)
	changes := applying(t, f)
	require.NoError(t, os.Remove(changes[0].Path))

	proposal, err := f.GetProposal(changes[0].Proposal)
	require.NoError(t, err)
	assert.Len(t, proposal.Rows, 2)
	require.NoError(t, f.SetProposalChoices(proposal.Run, []string{changes[1].Path}, "accepted"))
	require.NoError(t, f.DismissProposal(proposal.Run))
}

// withdrawing is a program during whose choice of a model the person takes their
// yes back.
type withdrawing struct {
	*standIn
	store *storage.SQLiteStore
}

func (p *withdrawing) Start(ctx context.Context, l agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	if _, err := p.standIn.Start(ctx, l, tools, sink); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *withdrawing) SetModel(context.Context, string) error {
	return p.store.SaveAgent(storage.Agent{ID: "codex", Source: storage.AgentInstalled})
}

func TestChoosingAModelDoesNotBringTheYesBack(t *testing.T) {
	f := newAssistantApp(t)
	f.agents.runner = &withdrawing{f.program, f.store}
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	require.NoError(t, f.SetAssistantModel("codex", "large"))

	added, _, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.Zero(t, added.ConsentVersion)
	assert.Equal(t, "large", added.Model)
}

func TestASecondMessageShowsNoJobOfItsOwn(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error {
		_, err := f.AskAssistant(AssistantPrompt{Text: "second"})
		assert.ErrorIs(t, err, errAssistantBusy)
		_, err = f.ContinueAssistant()
		assert.ErrorIs(t, err, errAssistantBusy)
		assert.Len(t, f.jobs.Jobs(), 1)
		return nil
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)
}

// slowEnd is a program that needs a moment to end.
type slowEnd struct {
	*standIn
	ended atomic.Bool
}

func (p *slowEnd) Start(ctx context.Context, l agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	if _, err := p.standIn.Start(ctx, l, tools, sink); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *slowEnd) Close(ctx context.Context) error {
	select {
	case <-time.After(200 * time.Millisecond):
		p.ended.Store(true)
	case <-ctx.Done():
		return ctx.Err()
	}
	return p.standIn.Close(ctx)
}

// The app's context is cancelled first when it closes. Ending a conversation must
// not be cut short by that.
func TestStoppingOutlivesTheAppsContext(t *testing.T) {
	f := newAssistantApp(t)
	program := &slowEnd{standIn: f.program}
	f.agents.runner = program
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stop, done := endingContext(ctx)
	defer done()
	require.NoError(t, f.conversationManager().Stop(stop))
	assert.True(t, program.ended.Load())
}

func TestShutdownEndsTheAssistant(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	f.Shutdown()

	select {
	case <-f.program.done:
	default:
		t.Fatal("the program still runs")
	}
}

// An offer is made only for the folder the window shows: one that could be read.
func TestTheShownFolderIsTheOneThatWasScanned(t *testing.T) {
	a := photoInfoApp(t)
	window := reviewWindow{a}
	dir := t.TempDir()

	_, err := a.ScanDirectory(dir, "1")
	require.NoError(t, err)
	assert.Equal(t, dir, window.ShownFolder())

	_, err = a.ScanDirectory(filepath.Join(dir, "gone"), "2")
	require.Error(t, err)
	assert.Empty(t, window.ShownFolder())

	older, newer := a.folderShows(dir), a.folderShows(filepath.Join(dir, "newer"))
	newer(nil)
	older(nil)
	assert.Equal(t, filepath.Join(dir, "newer"), window.ShownFolder(), "a scan that was overtaken says nothing")
}

func TestAnAssistantCanAskForANameThatThePersonWrote(t *testing.T) {
	f := newAssistantApp(t)
	person, err := f.store.SaveFaceCluster(actor(f.store), &storage.FaceCluster{FolderPath: f.dir, Label: "Person 1", PhotoCount: 1})
	require.NoError(t, err)
	_, err = f.store.SaveFaceDetection(actor(f.store), &storage.FaceDetection{PhotoPath: filepath.Join(f.dir, "one.jpg"), ClusterID: &person})
	require.NoError(t, err)
	var answer map[string]any
	f.program.script = func(sink agent.Sink, _ []agent.Block) error {
		f.call(t, sink, "people_list", `{}`)
		answer = f.call(t, sink, "people_set", `{"person":"person1","name":"Mia"}`)
		return nil
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err = f.AskAssistant(AssistantPrompt{Text: "The first one is Mia."})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(f.review.Requests().Waiting()) == 1 }, 10*time.Second, 10*time.Millisecond)
	assert.NotEmpty(t, answer)

	require.NoError(t, f.RenameFaceCluster(int(person), "Mimi"))
	assert.Empty(t, f.review.Requests().Waiting())
}

// A card loses its buttons when its request runs out and when the conversation
// ends, without anyone pressing anything.
func TestTheCardOfAnAssistantsRequestCloses(t *testing.T) {
	var later []func()
	afterFunc = func(_ time.Duration, fn func()) *time.Timer {
		later = append(later, fn)
		return nil
	}
	t.Cleanup(func() { afterFunc = time.AfterFunc })
	f := newAssistantApp(t)
	f.program.script = func(sink agent.Sink, _ []agent.Block) error {
		f.call(t, sink, "import_request", `{}`)
		return nil
	}
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "Add my photos."})
	require.NoError(t, err)
	last := func() assistant.RequestEvent {
		f.mu.Lock()
		defer f.mu.Unlock()
		events := f.events[assistant.EventRequest]
		if len(events) == 0 {
			return assistant.RequestEvent{}
		}
		event, _ := events[len(events)-1].(assistant.RequestEvent)
		return event
	}
	require.Eventually(t, func() bool { return last().State == assistant.RequestOpen }, 10*time.Second, 10*time.Millisecond)
	require.Len(t, later, 1, "it is looked at again when it runs out")
	later[0]()
	assert.Equal(t, assistant.RequestOpen, last().State, "it has not run out yet")

	require.NoError(t, f.StopAssistant())
	require.Eventually(t, func() bool { return last().State == assistant.RequestClosed }, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, conversationEnded, last().Outcome)
}
