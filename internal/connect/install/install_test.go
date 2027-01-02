package install

import (
	"cullsnap/internal/paths"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func linkIn(t *testing.T, home, target string) *link {
	t.Helper()
	dir := filepath.Join(home, ".local", "bin")
	return newLink(dir, target, "", "", dir, filepath.Join(home, "record", "install.json"),
		[]string{filepath.Join(home, "brew", "cullsnap")})
}

func stateOf(t *testing.T, c Command) State {
	t.Helper()
	status, err := c.Status()
	require.NoError(t, err)
	return status.State
}

func TestTheLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	home := t.TempDir()
	app := filepath.Join(home, "CullSnap")
	require.NoError(t, os.WriteFile(app, []byte("app"), 0o700))
	l := linkIn(t, home, app)

	status, err := l.Status()
	require.NoError(t, err)
	assert.Equal(t, Status{State: Missing, Path: l.path, OnPath: true}, status)

	require.NoError(t, l.Install())
	require.NoError(t, l.Install())
	dest, err := os.Readlink(l.path)
	require.NoError(t, err)
	assert.Equal(t, app, dest)
	assert.Equal(t, Installed, stateOf(t, l))

	// The app has moved: ours, to repair.
	moved := linkIn(t, home, filepath.Join(home, "elsewhere", "app.bin"))
	assert.Equal(t, NeedsRepair, stateOf(t, moved))
	require.NoError(t, moved.Install())
	assert.Equal(t, Installed, stateOf(t, moved))

	require.NoError(t, moved.Remove())
	assert.Equal(t, Missing, stateOf(t, moved))
	assert.FileExists(t, app)
}

func TestAProgramThatIsNotOursStays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	home := t.TempDir()
	l := linkIn(t, home, filepath.Join(home, "CullSnap"))
	require.NoError(t, os.MkdirAll(filepath.Dir(l.path), 0o700))
	other := filepath.Join(home, "other")
	require.NoError(t, os.WriteFile(other, []byte("theirs"), 0o700))

	for name, put := range map[string]func() error{
		"a file":            func() error { return os.WriteFile(l.path, []byte("theirs"), 0o700) },
		"a link to another": func() error { return os.Symlink(other, l.path) },
		"a folder":          func() error { return os.Mkdir(l.path, 0o700) },
	} {
		require.NoError(t, put(), name)
		assert.Equal(t, Foreign, stateOf(t, l), name)
		assert.ErrorIs(t, l.Install(), ErrForeign, name)
		assert.ErrorIs(t, l.Remove(), ErrForeign, name)
		_, err := os.Lstat(l.path)
		require.NoError(t, err, name)
		require.NoError(t, os.Remove(l.path))
	}
}

func TestALinkSomebodyElseMadeIsRecognisedAndKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	home := t.TempDir()
	l := linkIn(t, home, filepath.Join(home, "CullSnap"))
	require.NoError(t, os.MkdirAll(filepath.Dir(l.others[0]), 0o700))
	require.NoError(t, os.Symlink(l.target, l.others[0]))

	status, err := l.Status()
	require.NoError(t, err)
	assert.Equal(t, Status{State: Installed, Path: l.others[0], OnPath: true}, status)
	require.NoError(t, l.Remove())
	_, err = os.Lstat(l.others[0])
	assert.NoError(t, err)
}

func TestNoLinkIntoAFolderThatGoesAway(t *testing.T) {
	home := t.TempDir()
	for _, target := range []string{
		"/private/var/folders/x/AppTranslocation/y/d/CullSnap.app/Contents/MacOS/CullSnap",
		"/Volumes/CullSnap/CullSnap.app/Contents/MacOS/CullSnap",
	} {
		l := linkIn(t, home, target)
		l.goos = "darwin"
		assert.ErrorContains(t, l.Install(), "Applications folder", target)
		assert.NoFileExists(t, l.path)
	}
}

func TestAnAppImageIsLinkedWhereItLies(t *testing.T) {
	mount := filepath.Join(t.TempDir(), ".mount_x")
	running := filepath.Join(mount, "usr", "bin", "CullSnap")
	own := newLink("bin", running, "CullSnap.AppImage", mount, "", "r", nil)
	assert.Equal(t, "CullSnap.AppImage", own.target)

	// A terminal that is an AppImage hands its variables on.
	installed := filepath.Join(t.TempDir(), "CullSnap")
	foreign := newLink("bin", installed, "Terminal.AppImage", mount, "", "r", nil)
	assert.Equal(t, installed, foreign.target)
	assert.Equal(t, installed, newLink("bin", installed, "Terminal.AppImage", "", "", "r", nil).target)
}

// Each way of knowing a link as ours, alone.
func TestALinkIsKnownByTheRecordOrByItsName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	home := t.TempDir()
	require.NoError(t, linkIn(t, home, filepath.Join(home, "app.bin")).Install())
	moved := linkIn(t, home, filepath.Join(home, "new.bin"))
	assert.Equal(t, NeedsRepair, stateOf(t, moved), "by the record")

	require.NoError(t, moved.record.remove())
	assert.Equal(t, Foreign, stateOf(t, moved))
	require.NoError(t, os.Remove(moved.path))
	require.NoError(t, os.Symlink(filepath.Join(home, "old", "CullSnap-linux-amd64"), moved.path))
	assert.Equal(t, NeedsRepair, stateOf(t, moved), "by its name")
}

func TestARepairThatCannotBeNotedKeepsTheOldLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	home := t.TempDir()
	require.NoError(t, linkIn(t, home, filepath.Join(home, "CullSnap")).Install())
	moved := linkIn(t, home, filepath.Join(home, "CullSnap-new"))
	require.NoError(t, os.WriteFile(filepath.Join(home, "file"), nil, 0o600))
	moved.record = recordFile(filepath.Join(home, "file", "install.json"))
	require.Error(t, moved.Install())
	dest, err := os.Readlink(moved.path)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "CullSnap"), dest)
}

// A harness keeps `cullsnap mcp` open, and Windows then refuses the rename.
func TestAnUpdateWhileTheCommandRuns(t *testing.T) {
	dir := t.TempDir()
	path := &fakePath{value: "a"}
	require.NoError(t, programIn(dir, "one", path).Install())

	busy := func(string, string) error { return errors.New("in use") }
	for _, content := range []string{"two", "three"} {
		newer := programIn(dir, content, path)
		newer.rename = busy
		require.Error(t, newer.Refresh())
		assert.Equal(t, NeedsRepair, stateOf(t, newer), content)
		require.Error(t, newer.Install())
	}
	left, err := os.ReadDir(filepath.Join(dir, "bin"))
	require.NoError(t, err)
	assert.Len(t, left, 1)

	// At the next start it goes, and it can still be removed.
	newer := programIn(dir, "three", path)
	require.NoError(t, newer.Refresh())
	assert.Equal(t, Installed, stateOf(t, newer))
	require.NoError(t, newer.Remove())
	assert.Equal(t, "a", path.value)
}

func TestAFileThatWasChangedWhileWritingIsNotInstalled(t *testing.T) {
	path := &fakePath{}
	p := programIn(t.TempDir(), "one", path)
	p.readBack = func(string) ([]byte, error) { return []byte("cleaned"), nil }
	assert.ErrorContains(t, p.Install(), "virus scanner")
	assert.NoFileExists(t, p.path)
	assert.Zero(t, path.writes)
}

func TestOurFolderIsFoundOnPathHoweverItIsWritten(t *testing.T) {
	dir := t.TempDir()
	for _, entry := range []string{strings.ToUpper(filepath.Join(dir, "bin")), filepath.Join(dir, "bin") + `\`} {
		path := &fakePath{value: "a;" + entry}
		p := programIn(dir, "one", path)
		require.NoError(t, p.Install())
		status, err := p.Status()
		require.NoError(t, err)
		assert.True(t, status.OnPath, entry)
		assert.Zero(t, path.writes, entry)
		require.NoError(t, p.Remove())
	}
}

func TestALinkInTheProgramsPlaceStays(t *testing.T) {
	dir := t.TempDir()
	p := programIn(dir, "one", &fakePath{})
	require.NoError(t, os.MkdirAll(filepath.Dir(p.path), 0o700))
	target := filepath.Join(dir, "target")
	require.NoError(t, os.WriteFile(target, []byte("one"), 0o700))
	if err := os.Symlink(target, p.path); err != nil {
		t.Skip("links cannot be made here:", err)
	}
	assert.Equal(t, Foreign, stateOf(t, p))
	assert.ErrorIs(t, p.Remove(), ErrForeign)
}

func TestARedirectedDataFolderKeepsTheCommandInside(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(paths.DataDirEnv, dir)
	command, err := New(filepath.Join(dir, "install.json"))
	require.NoError(t, err)
	status, err := command.Status()
	require.NoError(t, err)
	assert.Equal(t, Missing, status.State)
	assert.Equal(t, filepath.Join(dir, "bin"), filepath.Dir(status.Path))
}

type fakePath struct {
	value  string
	expand bool
	writes int
}

func (f *fakePath) Read() (string, bool, error) { return f.value, f.expand, nil }

func (f *fakePath) Write(value string, expand bool) error {
	f.value, f.expand, f.writes = value, expand, f.writes+1
	return nil
}

func programIn(dir string, content string, path *fakePath) *program {
	return &program{
		path:    filepath.Join(dir, "bin", "cullsnap.exe"),
		content: []byte(content),
		userDir: path,
		record:  recordFile(filepath.Join(dir, "install.json")),
	}
}

func TestTheProgram(t *testing.T) {
	dir := t.TempDir()
	const before = `%USERPROFILE%\tools;;C:\Program Files\x\;`
	path := &fakePath{value: before, expand: true}
	p := programIn(dir, "one", path)
	assert.Equal(t, Missing, stateOf(t, p))

	require.NoError(t, p.Install())
	require.NoError(t, p.Install())
	assert.Equal(t, Installed, stateOf(t, p))
	assert.Equal(t, before+filepath.Dir(p.path), path.value)
	assert.True(t, path.expand)
	assert.Equal(t, 1, path.writes)
	left, err := os.ReadDir(filepath.Dir(p.path))
	require.NoError(t, err)
	assert.Len(t, left, 1, "no half written files")

	// A newer CullSnap brings its own at the next start.
	newer := programIn(dir, "two", path)
	assert.Equal(t, NeedsRepair, stateOf(t, newer))
	require.NoError(t, newer.Refresh())
	assert.Equal(t, Installed, stateOf(t, newer))

	require.NoError(t, newer.Remove())
	assert.Equal(t, Missing, stateOf(t, newer))
	assert.Equal(t, before, path.value, "Path is as it was, byte for byte")
}

func TestWhatWasAddedToPathSinceStays(t *testing.T) {
	dir := t.TempDir()
	path := &fakePath{value: "a"}
	p := programIn(dir, "one", path)
	require.NoError(t, p.Install())
	path.value += ";b"
	require.NoError(t, p.Remove())
	assert.Equal(t, "a;b", path.value)
}

func TestAFolderThatWasOnPathAlreadyStays(t *testing.T) {
	dir := t.TempDir()
	path := &fakePath{value: filepath.Join(dir, "bin")}
	p := programIn(dir, "one", path)
	require.NoError(t, p.Install())
	require.NoError(t, p.Remove())
	assert.Equal(t, filepath.Join(dir, "bin"), path.value)
	assert.Zero(t, path.writes)
}

func TestAnotherProgramOfThatNameStays(t *testing.T) {
	dir := t.TempDir()
	path := &fakePath{}
	p := programIn(dir, "ours", path)
	require.NoError(t, os.MkdirAll(filepath.Dir(p.path), 0o700))
	require.NoError(t, os.WriteFile(p.path, []byte("theirs"), 0o700))

	assert.Equal(t, Foreign, stateOf(t, p))
	assert.ErrorIs(t, p.Install(), ErrForeign)
	assert.ErrorIs(t, p.Remove(), ErrForeign)
	require.NoError(t, p.Refresh())
	data, err := os.ReadFile(p.path)
	require.NoError(t, err)
	assert.Equal(t, "theirs", string(data))
	assert.Zero(t, path.writes)
}

func TestABuildWithoutTheProgramSaysSo(t *testing.T) {
	p := programIn(t.TempDir(), "", &fakePath{})
	p.content = nil
	assert.ErrorIs(t, p.Install(), errNoProgram)
	assert.NoError(t, p.Refresh())
}

func TestADamagedRecordOwnsNothing(t *testing.T) {
	f := recordFile(filepath.Join(t.TempDir(), "install.json"))
	require.NoError(t, os.WriteFile(string(f), []byte("{"), 0o600))
	r, err := f.read()
	require.NoError(t, err)
	assert.Equal(t, record{}, r)
}
