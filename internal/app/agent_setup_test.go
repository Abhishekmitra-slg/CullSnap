package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/jobs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeInstaller keeps in memory what would be on the disk.
type fakeInstaller struct {
	installed map[string]bool
	install   func(ctx context.Context, progress func(done, total int64)) error
	removed   []string
	cleaned   int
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
	return install.Program{}, nil
}

func (f *fakeInstaller) Remove(id string) error {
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
	for _, info := range agents {
		if info.ID == id {
			return info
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
	assert.Equal(t, agent.ConsentVersion, added.ConsentVersion)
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
