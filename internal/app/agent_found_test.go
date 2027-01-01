package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// launched notes how the program was to be started.
type launched struct {
	*standIn
	launch agent.Launch
}

func (p *launched) Start(ctx context.Context, l agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	p.launch = l
	return p.standIn.Start(ctx, l, tools, sink)
}

// program writes a file that passes for one.
func program(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
	path, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	return path
}

// newFoundApp has no assistant added and one folder to find Codex in.
func newFoundApp(t *testing.T) (f *assistantApp, runner *launched, codex string) {
	t.Helper()
	f, installer, _ := newSetupApp(t)
	installer.installed = map[string]bool{}
	bin := t.TempDir()
	name := "codex-acp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	codex = program(t, bin, name, "codex")
	f.agents.places = []string{bin}
	f.agents.searchPathDone = true // no shell is asked
	runner = &launched{standIn: f.program}
	f.agents.runner = runner
	f.program.script = func(agent.Sink, []agent.Block) error { return nil }
	return f, runner, codex
}

func talk(t *testing.T, f *assistantApp, id string) error {
	t.Helper()
	if err := f.StartAssistant(id, f.dir); err != nil {
		return err
	}
	_, err := f.AskAssistant(AssistantPrompt{Text: "hello"})
	return err
}

func TestAFoundAssistantIsStartedAsItWasAdded(t *testing.T) {
	f, runner, codex := newFoundApp(t)
	found, err := f.FindAgents()
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "codex", found[0].Agent)
	assert.Equal(t, codex, found[0].Path)

	assert.ErrorIs(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion+1), errSheetChanged)
	assert.ErrorIs(t, f.AddFoundAgent("p999", agent.ConsentVersion), errNotFound)
	assert.ErrorIs(t, f.AddCustomAgent(found[0].ID, nil, agent.ConsentVersion), errNotFound)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))

	info := infoOf(t, f, "codex")
	assert.Equal(t, assistantFound, info.State)
	assert.True(t, info.SetUp)
	assert.False(t, info.Updated)

	require.NoError(t, talk(t, f, "codex"))
	assert.Equal(t, codex, runner.launch.Path)
	assert.Equal(t, agent.RecogniseCodex, runner.launch.Recognise, "the catalog's lockdown holds for it too")

	// It updates itself: said, and started all the same.
	require.NoError(t, os.WriteFile(codex, []byte("codex, a newer one"), 0o755))
	assert.True(t, infoOf(t, f, "codex").Updated)
	require.NoError(t, talk(t, f, "codex"))

	require.NoError(t, os.Remove(codex))
	assert.Equal(t, assistantMissing, infoOf(t, f, "codex").State)
	assert.ErrorIs(t, f.EnableAgent("codex", agent.ConsentVersion), errProgramGone)
	runner.launch = agent.Launch{}
	assert.ErrorIs(t, talk(t, f, "codex"), errProgramGone)
	assert.Empty(t, runner.launch.Path)
}

func TestAProgramOthersCanChangeIsNotStarted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps this in access lists")
	}
	f, runner, codex := newFoundApp(t)
	found, err := f.FindAgents()
	require.NoError(t, err)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))
	require.NoError(t, os.Chmod(codex, 0o757))

	assert.ErrorIs(t, talk(t, f, "codex"), errProgramUnsafe)
	assert.Empty(t, runner.launch.Path)
	assert.Equal(t, assistantMissing, infoOf(t, f, "codex").State)
}

// A path that leads to another file by now is another program.
func TestALinkPutInItsPlaceIsNotStarted(t *testing.T) {
	f, runner, codex := newFoundApp(t)
	found, err := f.FindAgents()
	require.NoError(t, err)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))
	other := program(t, t.TempDir(), "other", "x")
	require.NoError(t, os.Remove(codex))
	if err := os.Symlink(other, codex); err != nil {
		t.Skip("links need rights here")
	}
	assert.ErrorIs(t, talk(t, f, "codex"), errProgramGone)
	assert.Empty(t, runner.launch.Path)
}

func TestACustomAssistantIsAddedFromTheDialogAlone(t *testing.T) {
	f, runner, _ := newFoundApp(t)
	f.agents.pick = func() (string, error) { return "", nil }
	chosen, err := f.ChooseCustomAgent()
	require.NoError(t, err)
	assert.Nil(t, chosen)

	own := program(t, t.TempDir(), "mine", "x")
	f.agents.pick = func() (string, error) { return own, nil }
	chosen, err = f.ChooseCustomAgent()
	require.NoError(t, err)
	assert.ErrorIs(t, f.AddFoundAgent(chosen.ID, agent.ConsentVersion), errNotFound)
	assert.ErrorIs(t, f.AddCustomAgent(chosen.ID, make([]string, maxArguments+1), agent.ConsentVersion), errTooManyArguments)
	require.NoError(t, f.AddCustomAgent(chosen.ID, []string{"--acp"}, agent.ConsentVersion))
	require.NoError(t, f.AddCustomAgent(chosen.ID, nil, agent.ConsentVersion))

	info := infoOf(t, f, "custom-1")
	assert.True(t, info.Custom)
	assert.True(t, info.SetUp)
	assert.Equal(t, "mine", info.Name)
	assert.Equal(t, "custom-2", infoOf(t, f, "custom-2").ID)

	require.NoError(t, talk(t, f, "custom-1"))
	assert.Equal(t, own, runner.launch.Path)
	assert.Equal(t, []string{"--acp"}, runner.launch.Args)
	assert.Equal(t, agent.RecogniseNothing, runner.launch.Recognise, "every permission it asks for is refused")

	require.NoError(t, f.RemoveAgent("custom-1"))
	_, found, err := f.store.Agent("custom-1")
	require.NoError(t, err)
	assert.False(t, found)
	assert.FileExists(t, own, "CullSnap deletes nothing of the person's")
	assert.ErrorIs(t, f.RemoveAgent("custom-9"), errUnknownAssistant)
}

// Adding takes the place of what was there, and ends its conversation.
func TestAddingAFoundOneEndsTheInstalledOnesConversation(t *testing.T) {
	f, installer, running, _ := newTalkingApp(t)
	bin := t.TempDir()
	name := "codex-acp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	program(t, bin, name, "codex")
	f.agents.places, f.agents.searchPathDone = []string{bin}, true
	found, err := f.FindAgents()
	require.NoError(t, err)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))
	assert.True(t, ended(running))
	added, _, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.Equal(t, storage.AgentFound, added.Source)
	assert.Empty(t, installer.removed)
}
