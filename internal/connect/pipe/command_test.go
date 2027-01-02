package pipe

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWhatTheProgramReadsOfALine(t *testing.T) {
	got := read([]string{"photo", "view", "--connection", "cabcdef", "--to=out", "-"})
	assert.Equal(t, line{id: "cabcdef", to: "out", input: true, rest: []string{"photo", "view", "--to=out", "-"}}, got)
	got = read([]string{"photos", "list", "--connection=cabcdef", "--", "--connection", "x"})
	assert.Equal(t, line{id: "cabcdef", rest: []string{"photos", "list", "--", "--connection", "x"}}, got)
}

func TestWhatWorksWithoutTheApp(t *testing.T) {
	t.Setenv(Switch, "1")
	for _, test := range []struct {
		args []string
		code int
	}{
		{nil, ExitDone},
		{[]string{"help"}, ExitDone},
		{[]string{"version"}, ExitDone},
		{[]string{"status"}, ExitNotRunning},
		{[]string{"open", "/a/folder"}, ExitUsage},
		{[]string{"photos", "list"}, ExitUsage},
		{[]string{"photos", "list", "--connection", "../x"}, ExitUsage},
		{[]string{"photos", "list", "--connection", "cabcdef"}, ExitNotConnected},
	} {
		got := Command(t.TempDir(), "v1", test.args, Terminal{}, nil, io.Discard, io.Discard)
		assert.Equal(t, test.code, got, test.args)
	}
}

func TestAPictureNeverReplacesAFileOrLeavesItsFolder(t *testing.T) {
	dir := t.TempDir()
	path, err := save(".", dir, FileFrame("p1.jpg", []byte("new")))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "p1.jpg"), path)
	_, err = save(dir, "", FileFrame("p1.jpg", []byte("other")))
	require.Error(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(content))

	for _, name := range []string{"../p2.jpg", `..\p2.jpg`, "sub/p2.jpg", "..", ".", "", "c:p2.jpg"} {
		_, err = save(dir, "", FileFrame(name, []byte("x")))
		require.Error(t, err, name)
	}
	_, err = save("", dir, FileFrame("p3.jpg", []byte("x")))
	require.Error(t, err, "no folder was named")
	_, err = save(dir, "", []byte{0, 9, 'a'})
	require.Error(t, err)
}

func TestAFrameSaysHowLongItIs(t *testing.T) {
	var sent bytes.Buffer
	require.NoError(t, WriteFrame(&sent, FrameOutput, []byte("hello")))
	kind, data, err := ReadFrame(&sent, MaxFrame)
	require.NoError(t, err)
	assert.Equal(t, FrameOutput, kind)
	assert.Equal(t, "hello", string(data))
	_, _, err = ReadFrame(bytes.NewReader([]byte{FrameOutput, 0xff, 0xff, 0xff, 0xff}), MaxFrame)
	require.Error(t, err)
}

func TestWhatIsWrongIsSaidBeforeConnecting(t *testing.T) {
	t.Setenv(Switch, "1")
	config := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(config, Folder), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(config, Folder, SecretFile("cabcdef")), []byte("s"), 0o600))
	run := func(in io.Reader, args ...string) (int, string) {
		var said bytes.Buffer
		code := Command(config, "v1", append(args, "--connection", "cabcdef"), Terminal{Dir: config}, in, io.Discard, &said)
		return code, said.String()
	}
	long := make([]string, MaxHello/8)
	for i := range long {
		long[i] = "DSC_0001.jpg"
	}
	code, said := run(nil, append([]string{"photo", "details"}, long...)...)
	assert.Equal(t, ExitUsage, code)
	assert.Contains(t, said, "too many arguments")

	code, said = run(nil, "photo", "view", "p1", "--to", "missing")
	assert.Equal(t, ExitUsage, code)
	assert.Contains(t, said, "--to")

	code, said = run(bytes.NewReader(make([]byte, MaxInput+1)), "photo", "details", "-")
	assert.Equal(t, ExitUsage, code)
	assert.Contains(t, said, "too large")

	code, _ = run(bytes.NewReader(make([]byte, MaxInput)), "photo", "details", "-")
	assert.Equal(t, ExitNotRunning, code)
}

func TestOnlyALinkNamedCullsnapRunsCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gets a program of its own, not a link")
	}
	dir := t.TempDir()
	app := filepath.Join(dir, "CullSnap-app")
	require.NoError(t, os.WriteFile(app, []byte("#!/bin/sh\n"), 0o700))
	link := filepath.Join(dir, "cullsnap")
	if err := os.Symlink(app, link); err != nil {
		t.Skip("links cannot be made here:", err)
	}
	other := filepath.Join(dir, "other")
	require.NoError(t, os.Mkdir(other, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(other, "cullsnap"), []byte("#!/bin/sh\n"), 0o700))
	require.NoError(t, os.Symlink(app, filepath.Join(other, "CullSnap")+"-2"))

	assert.True(t, calledAsCommand([]string{link}))
	assert.False(t, calledAsCommand([]string{filepath.Join(other, "cullsnap")}), "a file of that name is the app")
	assert.False(t, calledAsCommand([]string{filepath.Join(other, "CullSnap-2")}))
	assert.False(t, calledAsCommand([]string{filepath.Join(dir, "missing", "cullsnap")}))
	t.Setenv("PATH", dir)
	assert.True(t, calledAsCommand([]string{"cullsnap"}), "as a shell passes it")

	t.Setenv(Switch, "1")
	_, ran := Main([]string{link}, "v1")
	assert.False(t, ran, "without arguments the link opens the window")

	t.Setenv(Switch, "")
	_, ran = Main([]string{link, "status"}, "v1")
	assert.False(t, ran, "while the feature is off the link opens the window")
}
