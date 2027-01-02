package pipe

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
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
		{[]string{"open"}, ExitUsage},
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
	kind, data, err := ReadFrame(&sent)
	require.NoError(t, err)
	assert.Equal(t, FrameOutput, kind)
	assert.Equal(t, "hello", string(data))
	_, _, err = ReadFrame(bytes.NewReader([]byte{FrameOutput, 0xff, 0xff, 0xff, 0xff}))
	require.Error(t, err)
}
