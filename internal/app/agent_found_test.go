package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	assert.Equal(t, assistantUnsafe, infoOf(t, f, "codex").State)
	assert.ErrorIs(t, f.EnableAgent("codex", agent.ConsentVersion), errProgramUnsafe)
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
	args := []string{"--acp", "{home}"}
	require.NoError(t, f.AddCustomAgent(chosen.ID, args, agent.ConsentVersion))
	require.NoError(t, f.AddCustomAgent(chosen.ID, nil, agent.ConsentVersion))

	added := customAssistants(t, f)
	require.Len(t, added, 2)
	first := added[0]
	if len(first.Args) == 0 {
		first = added[1]
	}
	assert.NotEqual(t, added[0].ID, added[1].ID)
	info := infoOf(t, f, first.ID)
	assert.True(t, info.Custom)
	assert.True(t, info.SetUp)
	assert.Equal(t, "mine", info.Name)

	require.NoError(t, talk(t, f, first.ID))
	assert.Equal(t, own, runner.launch.Path)
	assert.Equal(t, args, runner.launch.Args, "what the person typed stays as it is")
	assert.Equal(t, agent.RecogniseNothing, runner.launch.Recognise, "every permission it asks for is refused")

	require.NoError(t, f.RemoveAgent(first.ID))
	_, found, err := f.store.Agent(first.ID)
	require.NoError(t, err)
	assert.False(t, found)
	assert.FileExists(t, own, "CullSnap deletes nothing of the person's")
	assert.ErrorIs(t, f.RemoveAgent("custom-9"), errUnknownAssistant)

	// The id of the removed one stays its own.
	require.NoError(t, f.AddCustomAgent(chosen.ID, nil, agent.ConsentVersion))
	for _, again := range customAssistants(t, f) {
		assert.NotEqual(t, first.ID, again.ID)
	}
}

func customAssistants(t *testing.T, f *assistantApp) []storage.Agent {
	t.Helper()
	stored, err := f.store.Agents()
	require.NoError(t, err)
	return slices.DeleteFunc(stored, func(a storage.Agent) bool { return a.Source != storage.AgentCustom })
}

// Picked in the dialog, a known assistant is still that one, with its own tools
// switched off.
func TestAKnownAssistantChosenInTheDialogIsThatOne(t *testing.T) {
	f, runner, codex := newFoundApp(t)
	dist := filepath.Join(t.TempDir(), "pkg", "dist")
	require.NoError(t, os.MkdirAll(dist, 0o755))
	script := program(t, dist, "index.js", "x")
	writeCodexPackage(t, filepath.Dir(dist), "2.18.0")
	for _, file := range []string{codex, script} {
		f.agents.pick = func() (string, error) { return file, nil }
		chosen, err := f.ChooseCustomAgent()
		require.NoError(t, err)
		assert.Equal(t, "codex", chosen.Agent)
		assert.ErrorIs(t, f.AddCustomAgent(chosen.ID, nil, agent.ConsentVersion), errNotFound)
		// A new search forgets what the last one offered, not what was chosen.
		_, err = f.FindAgents()
		require.NoError(t, err)
		require.NoError(t, f.AddFoundAgent(chosen.ID, agent.ConsentVersion))
		require.NoError(t, talk(t, f, "codex"))
		assert.Equal(t, file, runner.launch.Path)
		assert.Equal(t, agent.RecogniseCodex, runner.launch.Recognise)
	}
}

// writeCodexPackage writes the package.json of Codex's package into a folder.
func writeCodexPackage(t *testing.T, dir, version string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"),
		[]byte(`{"name":"@agentclientprotocol/codex-acp","version":"`+version+`"}`), 0o644))
}

func TestWhatIsSaidOfAFoundVersion(t *testing.T) {
	f, _, codex := newFoundApp(t)
	search := func() FoundAgent {
		found, err := f.FindAgents()
		require.NoError(t, err)
		require.Len(t, found, 1)
		return found[0]
	}

	unknown := search()
	assert.True(t, unknown.VersionUnknown)
	assert.False(t, unknown.TooOld || unknown.NewerThanTried)

	writeCodexPackage(t, filepath.Dir(codex), "1.0.0")
	old := search()
	assert.True(t, old.TooOld)
	assert.ErrorIs(t, f.AddFoundAgent(old.ID, agent.ConsentVersion), errTooOld)
	assert.ErrorIs(t, f.AddFoundAgent(unknown.ID, agent.ConsentVersion), errNotFound, "of an earlier search")

	writeCodexPackage(t, filepath.Dir(codex), "999.0.0")
	newer := search()
	assert.True(t, newer.NewerThanTried)
	assert.False(t, newer.VersionUnknown)

	writeCodexPackage(t, filepath.Dir(codex), "2.18.0")
	require.NoError(t, f.AddFoundAgent(search().ID, agent.ConsentVersion))
	assert.False(t, infoOf(t, f, "codex").NewerThanTried)
	// An update after adding is looked at again.
	writeCodexPackage(t, filepath.Dir(codex), "999.0.0")
	assert.True(t, infoOf(t, f, "codex").NewerThanTried)
}

func TestAFoundProgramGetsTheLoginShellsPath(t *testing.T) {
	f, runner, _ := newFoundApp(t)
	login := t.TempDir()
	f.agents.searchPath = login
	found, err := f.FindAgents()
	require.NoError(t, err)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))
	require.NoError(t, talk(t, f, "codex"))
	assert.True(t, slices.ContainsFunc(runner.launch.Env, func(v string) bool {
		name, value, _ := strings.Cut(v, "=")
		return strings.EqualFold(name, "PATH") && strings.HasPrefix(value, login+string(os.PathListSeparator))
	}), runner.launch.Env)
}

// What is offered under an id is that file, not whatever its path leads to by
// the time of the yes.
func TestAnOfferedProgramThatWasSwappedIsNotAdded(t *testing.T) {
	f, _, codex := newFoundApp(t)
	found, err := f.FindAgents()
	require.NoError(t, err)
	other := program(t, t.TempDir(), "other", "x")
	require.NoError(t, os.Remove(codex))
	if err := os.Symlink(other, codex); err != nil {
		t.Skip("links need rights here")
	}
	assert.ErrorIs(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion), errNotFound)
}

func TestAddingWaitsForAnotherChange(t *testing.T) {
	f, _, _ := newFoundApp(t)
	found, err := f.FindAgents()
	require.NoError(t, err)
	f.agents.changing.Store(true)
	assert.ErrorIs(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion), errSetupBusy)
	_, added, err := f.store.Agent("codex")
	require.NoError(t, err)
	assert.False(t, added)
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
