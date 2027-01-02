package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/connection"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rowOf(t *testing.T, p ConnectedProgram, group string) ProgramAllowed {
	t.Helper()
	for _, row := range p.Rows {
		if row.Group == group {
			return row
		}
	}
	t.Fatalf("no row for %s", group)
	return ProgramAllowed{}
}

func TestNothingOfConnectionsWithoutTheSwitch(t *testing.T) {
	a := &App{}
	_, err := a.GetConnections()
	require.ErrorIs(t, err, errProgramsOff)
	_, err = a.AddConnection("x", "script", connect.ConsentVersion)
	require.ErrorIs(t, err, errProgramsOff)
	require.ErrorIs(t, a.SetConnectionPermission("c", "marks", "allow"), errProgramsOff)
	require.ErrorIs(t, a.InstallCommand(), errProgramsOff)
	require.ErrorIs(t, a.RemoveCommand(), errProgramsOff)
	require.ErrorIs(t, a.ChooseConnectionFolder("c"), errProgramsOff)
}

func TestAProgramIsAddedAndChanged(t *testing.T) {
	a, _ := newConnectedApp(t)
	consent, err := a.GetConnectionConsent()
	require.NoError(t, err)
	list, err := actions.Default(agentLibrary{a})
	require.NoError(t, err)
	require.Contains(t, list.Seen(), actions.SeesFaces)
	for _, line := range append(list.Seen(), actions.SeesNames) {
		require.NotEmpty(t, programSees[line], line)
		assert.Contains(t, consent.Sees, programSees[line])
	}

	_, err = a.AddConnection("Nightly", "script", consent.Version+1)
	require.Error(t, err)
	added, err := a.AddConnection("Nightly", "script", consent.Version)
	require.NoError(t, err)
	assert.Equal(t, foldersShown, added.Folders)
	assert.Len(t, added.Rows, 12)
	assert.Equal(t, permissionAsk, rowOf(t, added, "marks").Value)
	assert.Equal(t, permissionAsk, rowOf(t, added, "paid").Value)
	assert.NotContains(t, rowOf(t, added, "paid").Choices, permissionAllow)
	assert.NotContains(t, rowOf(t, added, "move").Choices, permissionAllow)

	one := func() ConnectedProgram {
		all, err := a.GetConnections()
		require.NoError(t, err)
		require.Len(t, all.Programs, 1)
		return all.Programs[0]
	}
	require.NoError(t, a.SetConnectionPermission(added.ID, "marks", "off"))
	require.NoError(t, a.SetConnectionPermission(added.ID, "photos", "off"))
	assert.Equal(t, permissionOff, rowOf(t, one(), "marks").Value)
	assert.Equal(t, permissionOff, rowOf(t, one(), "photos").Value)
	assert.Equal(t, permissionOff, rowOf(t, one(), "faces").Value, "faces need the photos")
	for _, wrong := range [][2]string{{"marks", "allow"}, {"paid", "allow"}, {"move", "allow"}, {"export", "allow"}, {"open", "allow"}, {"lists", "ask"}, {"keys", "ask"}, {"marks", "yes"}} {
		require.ErrorIs(t, a.SetConnectionPermission(added.ID, wrong[0], wrong[1]), errNotOffered, wrong)
	}
	require.ErrorIs(t, a.SetConnectionPermission("cnobody", "marks", "ask"), errNoSuchProgram)

	require.NoError(t, a.PauseConnection(added.ID))
	assert.True(t, one().Paused)
	require.NoError(t, a.ResumeConnection(added.ID))
	assert.False(t, one().Paused)

	require.NoError(t, a.RemoveConnection(added.ID))
	all, err := a.GetConnections()
	require.NoError(t, err)
	assert.Empty(t, all.Programs)
	require.ErrorIs(t, a.PauseConnection(added.ID), errNoSuchProgram)
}

func TestFoldersComeFromTheSystemsDialogOnly(t *testing.T) {
	a, _ := newConnectedApp(t)
	added, err := a.AddConnection("Nightly", "script", connect.ConsentVersion)
	require.NoError(t, err)
	stored := func() string {
		c, ok := a.programs.manager.Connection(added.ID)
		require.True(t, ok)
		return c.Folders
	}
	// A path as the window's word is no choice.
	require.ErrorIs(t, a.SetConnectionFolders(added.ID, `["/"]`), errNotOffered)
	require.NoError(t, a.SetConnectionFolders(added.ID, foldersOpened))
	assert.Equal(t, connection.FoldersOpened, stored())

	shoot := t.TempDir()
	chosen := ""
	a.programs.chooseFolder = func() (string, error) { return chosen, nil }
	require.NoError(t, a.ChooseConnectionFolder(added.ID), "cancelled")
	assert.Equal(t, connection.FoldersOpened, stored())

	chosen = string(filepath.Separator)
	if volume := filepath.VolumeName(shoot); volume != "" {
		chosen = volume + chosen
	}
	require.ErrorIs(t, a.ChooseConnectionFolder(added.ID), errWholeDisk)

	chosen = shoot
	require.NoError(t, a.ChooseConnectionFolder(added.ID))
	require.NoError(t, a.ChooseConnectionFolder(added.ID))
	all, err := a.GetConnections()
	require.NoError(t, err)
	assert.Equal(t, foldersPicked, all.Programs[0].Folders)
	assert.Equal(t, []string{shoot}, all.Programs[0].Picked)
}

func TestTheEntryOfAProgramHoldsNoSecret(t *testing.T) {
	a, config := newConnectedApp(t)
	added, err := a.AddConnection("Claude", "claude-code", connect.ConsentVersion)
	require.NoError(t, err)
	entry, err := a.GetConnectionEntry(added.ID)
	require.NoError(t, err)
	assert.Equal(t, entryCommand, entry.Kind)
	assert.Contains(t, entry.Text, "claude mcp add --scope user cullsnap -- ")
	assert.Contains(t, entry.Text, "mcp --connection "+added.ID)
	assert.NotContains(t, entry.Text, readSecret(t, config, added.ID))
	executable, err := os.Executable()
	require.NoError(t, err)
	assert.Contains(t, entry.Text, quoted(executable, runtime.GOOS), "the command is not installed, so the app is named")

	script, err := a.AddConnection("Nightly", "script", connect.ConsentVersion)
	require.NoError(t, err)
	entry, err = a.GetConnectionEntry(script.ID)
	require.NoError(t, err)
	assert.Equal(t, ProgramEntry{Kind: entryScript}, entry, "the command is not installed")

	// With CULLSNAP_DATA_DIR the command lands below it, not in the real home.
	before, err := a.GetCommandInstall()
	require.NoError(t, err)
	assert.Equal(t, "missing", before.State)
	a.closeConnections(context.Background())
}

func readSecret(t *testing.T, config, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(config, pipe.Folder, pipe.SecretFile(id)))
	require.NoError(t, err)
	require.NotEmpty(t, data)
	return string(data)
}

func TestEveryKindOfProgramGetsWhatItReads(t *testing.T) {
	const path = "/home/sam/My Apps/it's/cullsnap"
	for _, tc := range []struct{ program, system, kind, want string }{
		{"codex", "linux", entryCommand, `codex mcp add cullsnap -- '/home/sam/My Apps/it'\''s/cullsnap' mcp --connection c123456`},
		{"copilot", "windows", entryCommand, `copilot mcp add cullsnap -- "/home/sam/My Apps/it's/cullsnap" mcp --connection c123456`},
		{"codex", "windows", entryCommand, `-- '/home/sam/My Apps/it''s/$x' mcp`},
		{"gemini", "linux", entrySettings, `"mcpServers"`},
		{"claude-desktop", "darwin", entrySettings, `"mcpServers"`},
		{"cursor", "linux", entrySettings, `"mcpServers"`},
		{"vscode", "linux", entrySettings, `"servers"`},
	} {
		t.Run(tc.program, func(t *testing.T) {
			target := path
			if strings.Contains(tc.want, "$x") {
				target = strings.Replace(path, "cullsnap", "$x", 1)
			}
			entry, err := programEntry(tc.program, target, "c123456", tc.system)
			require.NoError(t, err)
			assert.Equal(t, tc.kind, entry.Kind)
			assert.Contains(t, entry.Text, tc.want)
			if tc.kind == entrySettings {
				assert.True(t, json.Valid([]byte(entry.Text)))
			}
		})
	}
}

func TestALinkToAWholeDiskIsNotAFolder(t *testing.T) {
	a, _ := newConnectedApp(t)
	added, err := a.AddConnection("Nightly", "script", connect.ConsentVersion)
	require.NoError(t, err)
	root := string(filepath.Separator)
	if volume := filepath.VolumeName(t.TempDir()); volume != "" {
		root = volume + root
	}
	link := filepath.Join(t.TempDir(), "disk")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("links can't be made here: %v", err)
	}
	a.programs.chooseFolder = func() (string, error) { return link, nil }
	require.ErrorIs(t, a.ChooseConnectionFolder(added.ID), errWholeDisk)
}

// A list that was narrowed has to stay narrowed after a restart.
func TestPickedFoldersAddUpAndAreStored(t *testing.T) {
	a, _ := newConnectedApp(t)
	added, err := a.AddConnection("Nightly", "script", connect.ConsentVersion)
	require.NoError(t, err)
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		a.programs.chooseFolder = func() (string, error) { return dir, nil }
		require.NoError(t, a.ChooseConnectionFolder(added.ID))
	}
	stored, err := a.store.Connections()
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, []string{first, second}, pickedFolders(stored[0].Folders))

	require.NoError(t, a.RemoveConnectionFolder(added.ID, first))
	require.NoError(t, a.RemoveConnectionFolder(added.ID, "/never/picked"))
	require.NoError(t, a.RemoveConnectionFolder(added.ID, second))
	all, err := a.GetConnections()
	require.NoError(t, err)
	// With none left it stays a picked list: going back to "shown" would widen it.
	assert.Equal(t, foldersPicked, all.Programs[0].Folders)
	assert.Empty(t, all.Programs[0].Picked)
}

func TestAnotherWindowChangesNoPermission(t *testing.T) {
	first, _ := newConnectedApp(t)
	added, err := first.AddConnection("Nightly", "script", connect.ConsentVersion)
	require.NoError(t, err)
	second := photoInfoApp(t)
	second.startConnections()
	t.Cleanup(func() { second.closeConnections(context.Background()) })
	require.ErrorIs(t, second.SetConnectionPermission(added.ID, "marks", "off"), errProgramsElsewhere)
}

func TestRemovingAProgramEndsWhatIsKeptOfIt(t *testing.T) {
	a, s := newShell(t)
	_, said, code := s.run("", "photos", "list")
	require.Equal(t, pipe.ExitDone, code, said)
	require.NoError(t, a.RemoveConnection(s.id))
	runs, err := a.store.AIRuns(0, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.NotEmpty(t, runs[0].Outcome, "its run is closed in the record")
}

func TestAnotherCommandCalledCullsnapIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has a program of its own, tested in install")
	}
	a, _ := newConnectedApp(t)
	status, err := a.GetCommandInstall()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(status.Path), 0o700))
	require.NoError(t, os.WriteFile(status.Path, []byte("another program"), 0o600))
	require.ErrorIs(t, a.InstallCommand(), errOtherCommand)
	data, err := os.ReadFile(status.Path)
	require.NoError(t, err)
	assert.Equal(t, "another program", string(data))
}
