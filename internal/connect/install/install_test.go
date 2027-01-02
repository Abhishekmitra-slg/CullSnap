package install

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func linkIn(t *testing.T, home, target string) *link {
	t.Helper()
	l := newLink(home, target, "", filepath.Join(home, ".local", "bin"), filepath.Join(home, "record", "install.json"))
	l.others = []string{filepath.Join(home, "brew", "cullsnap")}
	return l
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
	l := newLink("/home/a", "/tmp/.mount_x/usr/bin/CullSnap", "/home/a/CullSnap.AppImage", "", "r")
	assert.Equal(t, "/home/a/CullSnap.AppImage", l.target)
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
