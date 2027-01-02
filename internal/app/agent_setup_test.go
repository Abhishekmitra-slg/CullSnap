package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/jobs"
	"cullsnap/internal/review"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeInstaller keeps in memory what would be on the disk.
type fakeInstaller struct {
	installed map[string]bool
	install   func(ctx context.Context, progress func(done, total int64)) error
	removed   []string
	cleaned   int
	onRemove  func() error
}

func (f *fakeInstaller) State(id string) (offered, current, any bool) {
	return true, f.installed[id], f.installed[id]
}

func (f *fakeInstaller) Sizes(id string) (downloadMB, diskMB int, dir string) {
	return 10, 40, filepath.Join("runtime", "agents", id)
}

func (f *fakeInstaller) Install(ctx context.Context, id, _ string, progress func(done, total int64)) error {
	if f.install != nil {
		if err := f.install(ctx, progress); err != nil {
			return err
		}
	}
	f.installed[id] = true
	return nil
}

func (f *fakeInstaller) Verify(context.Context, string) (install.Program, error) {
	return install.Program{Dir: "/installed"}, nil
}

func (f *fakeInstaller) Remove(id string) error {
	if f.onRemove != nil {
		if err := f.onRemove(); err != nil {
			return err
		}
	}
	delete(f.installed, id)
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeInstaller) CleanUp() error {
	f.cleaned++
	return nil
}

// newSetupApp has no assistant added yet, and returns the terms of Codex.
func newSetupApp(t *testing.T) (f *assistantApp, installer *fakeInstaller, terms string) {
	t.Helper()
	f = newAssistantApp(t)
	installer = &fakeInstaller{installed: map[string]bool{}}
	f.agents.install = installer
	require.NoError(t, f.store.DeleteAgent("codex"))
	agreement, err := f.GetAgentAgreement("codex")
	require.NoError(t, err)
	require.NotEmpty(t, agreement.License)
	require.NotEmpty(t, agreement.Command)
	return f, installer, agreement.Agreement
}

func infoOf(t *testing.T, f *assistantApp, id string) AgentInfo {
	t.Helper()
	agents, err := f.GetAgents()
	require.NoError(t, err)
	for i := range agents {
		if agents[i].ID == id {
			return agents[i]
		}
	}
	t.Fatalf("no assistant %s", id)
	return AgentInfo{}
}

func TestInstallingIsNotAYesToSendingPhotos(t *testing.T) {
	f, installer, terms := newSetupApp(t)
	assert.Equal(t, assistantAvailable, infoOf(t, f, "codex").State)

	require.NoError(t, f.InstallAgent("codex", terms))
	info := infoOf(t, f, "codex")
	assert.Equal(t, assistantInstalled, info.State)
	assert.False(t, info.SetUp)
	assert.Equal(t, 1, installer.cleaned)
	assert.ErrorIs(t, f.StartAssistant("codex", f.dir), errNotSetUp)

	assert.ErrorIs(t, f.EnableAgent("codex", agent.ConsentVersion+1), errSheetChanged)
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	assert.True(t, infoOf(t, f, "codex").SetUp)
	require.NoError(t, f.StartAssistant("codex", f.dir))

	// Installing again keeps the yes and the model.
	require.NoError(t, f.store.SetAgentModel("codex", "large"))
	require.NoError(t, f.InstallAgent("codex", terms))
	added, _, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.Equal(t, "large", added.Model)
	assert.True(t, f.consented(added))
}

// A yes to a sheet that spoke of the lock does not hold where the lock is gone.
func TestALostLockAsksAgain(t *testing.T) {
	f, _, terms := newSetupApp(t)
	locks := true
	f.agents.lockSupported = func() bool { return locks }
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	assert.True(t, infoOf(t, f, "codex").SetUp)

	locks = false
	assert.False(t, infoOf(t, f, "codex").SetUp)
	assert.ErrorIs(t, f.StartAssistant("codex", f.dir), errNotSetUp)

	// A yes to the sheet without the lock holds, also once there is one again.
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	assert.True(t, infoOf(t, f, "codex").SetUp)
	locks = true
	assert.True(t, infoOf(t, f, "codex").SetUp)
}

func TestInstallRefuses(t *testing.T) {
	f, installer, terms := newSetupApp(t)
	assert.ErrorIs(t, f.InstallAgent("nobody", terms), errUnknownAssistant)
	assert.ErrorIs(t, f.InstallAgent("codex", "2000-01-01"), errAgreementOld)
	claude, err := f.GetAgentAgreement("claude")
	require.NoError(t, err)
	assert.True(t, claude.Held)
	assert.ErrorIs(t, f.InstallAgent("claude", claude.Agreement), errInstallHeld)
	assert.Empty(t, f.jobs.Jobs(), "a refusal is not a job")
	assert.Empty(t, installer.installed)
	assert.ErrorIs(t, f.EnableAgent("codex", agent.ConsentVersion), errInstallFirst)
}

func TestAStoppedOrFailedInstallAddsNothing(t *testing.T) {
	f, installer, terms := newSetupApp(t)

	installer.install = func(context.Context, func(done, total int64)) error { return assert.AnError }
	assert.ErrorIs(t, f.InstallAgent("codex", terms), errInstallFailed)

	installer.install = func(ctx context.Context, progress func(done, total int64)) error {
		progress(1, 2)
		assert.ErrorIs(t, f.InstallAgent("gemini", infoTerms(t, f, "gemini")), errSetupBusy)
		assert.ErrorIs(t, f.RemoveAgent("codex"), errSetupBusy)
		running := f.jobs.Jobs()
		last := running[len(running)-1]
		assert.Equal(t, jobAssistantInstall, last.Kind)
		f.jobs.Stop(last.ID)
		return ctx.Err()
	}
	assert.ErrorIs(t, f.InstallAgent("codex", terms), errInstallStopped)
	done := f.jobs.Jobs()
	assert.Equal(t, jobs.Cancelled, done[len(done)-1].State)

	_, found, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.False(t, found)
}

func infoTerms(t *testing.T, f *assistantApp, id string) string {
	t.Helper()
	agreement, err := f.GetAgentAgreement(id)
	require.NoError(t, err)
	return agreement.Agreement
}

func TestRemovingEndsTheConversationAndTakesBackTheYes(t *testing.T) {
	f, installer, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	require.NoError(t, f.RemoveAgent("codex"))
	select {
	case <-f.program.done:
	default:
		t.Error("the program still runs")
	}
	assert.Equal(t, []string{"codex"}, installer.removed)
	_, err = f.AskAssistant(AssistantPrompt{Text: "again"})
	assert.ErrorIs(t, err, errNoConversation)
	assert.ErrorIs(t, f.StartAssistant("codex", f.dir), errNotSetUp)
	// A late yes does not add it again.
	assert.ErrorIs(t, f.EnableAgent("codex", agent.ConsentVersion), errInstallFirst)
	assert.Error(t, f.store.SetAgentConsent("codex", agent.ConsentVersion))
}

func TestNewTermsHaveToBeAcceptedAgain(t *testing.T) {
	f, _, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	require.NoError(t, f.store.SetAgentInstalled("codex", "2000-01-01"))

	info := infoOf(t, f, "codex")
	assert.Equal(t, assistantOutdated, info.State)
	assert.False(t, info.SetUp)
	assert.ErrorIs(t, f.StartAssistant("codex", f.dir), errAgreementChanged)
}

// A run with nothing left to decide must not take the place of one that has.
func TestOpenProposalsLeaveOutRunsWithoutPhotos(t *testing.T) {
	f := newAssistantApp(t)
	f.suggestPicks(t)
	for _, change := range applying(t, f) {
		require.NoError(t, os.Remove(change.Path))
	}
	waiting, err := f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	assert.Empty(t, waiting)
}

// Ending a conversation goes on although the app's context is over.
func TestStopAssistantOutlivesTheAppsContext(t *testing.T) {
	f := newAssistantApp(t)
	f.work.Start(context.Background(), nil)
	program := &slowEnd{standIn: f.program}
	f.agents.runner = program
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)

	f.work.Cancel()
	require.NoError(t, f.StopAssistant())
	assert.True(t, program.ended.Load())
}

// A conversation that was just stopped may still be writing its turn down; the
// next one takes a message all the same.
func TestTheNextConversationDoesNotWaitForTheLast(t *testing.T) {
	f := newAssistantApp(t)
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	f.agents.asking.Store(f.conversationManager().Number()) // a message of it waits
	_, err := f.AskAssistant(AssistantPrompt{Text: "second"})
	assert.ErrorIs(t, err, errAssistantBusy)

	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err = f.AskAssistant(AssistantPrompt{Text: "first of the new one"})
	assert.NoError(t, err)
}

// watched is a program that looks, when it is ended, at what must still be so.
type watched struct {
	*standIn
	onClose func()
	hang    chan struct{} // if set, ending waits for it
	closing chan struct{} // if set, closed when ending begins
	once    sync.Once
}

func (p *watched) Start(ctx context.Context, l agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	if _, err := p.standIn.Start(ctx, l, tools, sink); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *watched) Close(ctx context.Context) error {
	p.once.Do(func() {
		if p.closing != nil {
			close(p.closing)
		}
	})
	if p.hang != nil {
		select {
		case <-p.hang:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if p.onClose != nil {
		p.onClose()
	}
	return p.standIn.Close(ctx)
}

// newTalkingApp has Codex installed, set up and in a conversation.
func newTalkingApp(t *testing.T) (*assistantApp, *fakeInstaller, *watched, string) {
	t.Helper()
	f, installer, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	program := &watched{standIn: f.program}
	f.agents.runner = program
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	require.NoError(t, err)
	return f, installer, program, terms
}

func ended(p *watched) bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// The yes goes before the program is ended, and the files after.
func TestRemovingIsInOrder(t *testing.T) {
	f, installer, program, _ := newTalkingApp(t)
	var looked bool
	program.onClose = func() {
		looked = true
		_, found, err := f.store.Agent("codex")
		assert.NoError(t, err)
		assert.False(t, found, "the yes is still there")
		assert.Empty(t, installer.removed, "the files are gone")
	}
	require.NoError(t, f.RemoveAgent("codex"))
	assert.True(t, looked)
}

func TestInstallingAgainEndsTheConversationFirst(t *testing.T) {
	f, installer, program, terms := newTalkingApp(t)
	installer.install = func(context.Context, func(done, total int64)) error {
		assert.True(t, ended(program), "its files are replaced while it runs")
		return nil
	}
	require.NoError(t, f.InstallAgent("codex", terms))
	assert.True(t, ended(program))
}

func TestAProgramThatDoesNotEndStopsTheInstall(t *testing.T) {
	f, installer, program, terms := newTalkingApp(t)
	program.hang = make(chan struct{}) // never released
	f.agents.stopWithin = 100 * time.Millisecond
	installer.install = func(context.Context, func(done, total int64)) error {
		t.Error("installed over a running program")
		return nil
	}
	assert.ErrorIs(t, f.InstallAgent("codex", terms), errStillRunning)
}

// Removing one assistant leaves the conversation with another.
func TestRemovingAnotherAssistantEndsNothing(t *testing.T) {
	f, _, program, _ := newTalkingApp(t)
	require.NoError(t, f.RemoveAgent("gemini"))
	assert.False(t, ended(program))
	_, err := f.AskAssistant(AssistantPrompt{Text: "still there"})
	assert.NoError(t, err)
}

// A conversation that was just stopped is waited for before its files go.
func TestRemovingWaitsForAProgramThatIsBeingEnded(t *testing.T) {
	f, installer, program, _ := newTalkingApp(t)
	program.hang, program.closing = make(chan struct{}), make(chan struct{})
	installer.onRemove = func() error {
		assert.True(t, ended(program), "the files are deleted while it runs")
		return nil
	}
	stopped := make(chan error, 1)
	go func() { stopped <- f.StopAssistant() }()
	<-program.closing
	time.AfterFunc(200*time.Millisecond, func() { close(program.hang) })
	require.NoError(t, f.RemoveAgent("codex"))
	require.NoError(t, <-stopped)
	assert.Equal(t, []string{"codex"}, installer.removed)
}

// Removed while the files are being checked, the program never starts.
func TestRemovingDuringTheCheckStartsNothing(t *testing.T) {
	f, _, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	checking := make(chan struct{})
	f.agents.verify = func(ctx context.Context, _ string) (install.Program, error) {
		close(checking)
		<-ctx.Done()
		return install.Program{}, ctx.Err()
	}
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	require.NoError(t, f.StartAssistant("codex", f.dir))
	over := make(chan struct{})
	go func() {
		defer close(over)
		_, _ = f.AskAssistant(AssistantPrompt{Text: "hello"})
	}()
	<-checking
	require.NoError(t, f.RemoveAgent("codex"))
	<-over
	assert.Nil(t, f.program.done, "a program started")
}

func TestTheFirstStartIsTheOneThatWorks(t *testing.T) {
	f, _, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	require.NoError(t, f.EnableAgent("codex", agent.ConsentVersion))
	ask := func() {
		require.NoError(t, f.StartAssistant("codex", f.dir))
		_, _ = f.AskAssistant(AssistantPrompt{Text: "hello"})
	}
	f.program.script = func(agent.Sink, []agent.Block) error { return &agent.SignInError{} }
	ask()
	assert.True(t, f.program.first)
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	ask()
	assert.True(t, f.program.first, "the start before did not work")
	ask()
	assert.False(t, f.program.first)
}

func TestAStopAfterTheInstallIsTooLate(t *testing.T) {
	f, installer, terms := newSetupApp(t)
	installer.install = func(context.Context, func(done, total int64)) error {
		running := f.jobs.Jobs()
		f.jobs.Stop(running[len(running)-1].ID)
		return nil
	}
	require.NoError(t, f.InstallAgent("codex", terms))
	assert.Equal(t, assistantInstalled, infoOf(t, f, "codex").State)
	done := f.jobs.Jobs()
	assert.Equal(t, jobs.Done, done[len(done)-1].State)
}

func TestFilesThatStayCanBeRemovedAgain(t *testing.T) {
	f, installer, terms := newSetupApp(t)
	require.NoError(t, f.InstallAgent("codex", terms))
	installer.onRemove = func() error { return assert.AnError }
	assert.ErrorIs(t, f.RemoveAgent("codex"), errRemoveFailed)
	info := infoOf(t, f, "codex")
	assert.Equal(t, assistantAvailable, info.State)
	assert.True(t, info.Leftovers)

	installer.onRemove = nil
	require.NoError(t, f.RemoveAgent("codex"))
	assert.False(t, infoOf(t, f, "codex").Leftovers)
}

func TestAnotherSourceDoesNotInheritTheYes(t *testing.T) {
	f, _, terms := newSetupApp(t)
	require.NoError(t, f.store.SaveAgent(storage.Agent{ID: "codex", Source: "found", ConsentVersion: agent.ConsentVersion}))
	require.NoError(t, f.InstallAgent("codex", terms))
	added, _, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.Zero(t, added.ConsentVersion)
}

func TestAMessageJustAfterAStopHasNoConversation(t *testing.T) {
	f, _, _, _ := newTalkingApp(t)
	manager := f.conversationManager()
	require.NoError(t, f.StopAssistant())
	_, err := f.assistantTurn(context.Background(), manager, func() (agent.Turn, error) {
		t.Error("a turn ran")
		return agent.Turn{}, nil
	})
	assert.ErrorIs(t, err, errNoConversation)
}

// A turn that ends leaves the mark of a newer conversation's message.
func TestAnEndedTurnLeavesTheNextOnesMessage(t *testing.T) {
	f, _, _, _ := newTalkingApp(t)
	_, err := f.assistantTurn(context.Background(), f.conversationManager(), func() (agent.Turn, error) {
		f.agents.asking.Store(99)
		return agent.Turn{}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, int64(99), f.agents.asking.Load())
}

func TestOpenProposalsAreBounded(t *testing.T) {
	f := newAssistantApp(t)
	for i := range maxOpenProposals + 1 {
		path := filepath.Join(f.dir, fmt.Sprintf("p%d.jpg", i))
		require.NoError(t, os.WriteFile(path, []byte("photo"), 0o600))
		by, err := f.store.StartRun(trace.NewRun{
			Source: trace.Source{Kind: trace.KindAssistant, Ref: "codex"}, Kind: trace.RunTurn, Dir: f.dir,
		})
		require.NoError(t, err)
		turn := oneTurn{review.Acting{By: by, Kind: trace.KindAssistant, Ref: "codex", Folder: f.dir}}
		_, err = f.review.Desk("codex", turn).Mark(context.Background(), f.dir, false,
			[]actions.NewMark{{Files: []string{path}, Flag: actions.FlagPicked}})
		require.NoError(t, err)
	}
	waiting, err := f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	assert.Len(t, waiting, maxOpenProposals)
}

type oneTurn struct{ acting review.Acting }

func (t oneTurn) Now(context.Context) (review.Acting, error) { return t.acting, nil }
