package pipe

import (
	"bufio"
	"bytes"
	"cullsnap/internal/reread"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testID = "cabcdef"

func TestOnlyTheMCPStartIsTaken(t *testing.T) {
	for _, args := range [][]string{{"cullsnap"}, {"cullsnap", "--agent-bridge"}, {"cullsnap", "/some/folder"}} {
		_, asked := mcpArguments(args)
		assert.False(t, asked, "%v", args)
	}
	for _, args := range [][]string{{"--connection", testID}, {"--connection=" + testID}} {
		id, asked := mcpArguments(append([]string{"cullsnap", "mcp"}, args...))
		assert.True(t, asked)
		assert.Equal(t, testID, id, "%v", args)
	}
	for _, args := range [][]string{nil, {"--connection"}, {testID}, {"--conn", testID}, {"--connection", testID, "x"}} {
		id, asked := mcpArguments(append([]string{"cullsnap", "mcp"}, args...))
		assert.True(t, asked, "%v", args)
		assert.Empty(t, id, "%v", args)
	}
}

// app stands in for the running CullSnap: it answers one greeting and reports
// what it was sent.
func app(t *testing.T, answer string, socketMode os.FileMode, then ...string) (config string, greeted <-chan string) {
	t.Helper()
	config, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(config) })
	dir := filepath.Join(config, Folder)
	sockets := filepath.Join(config, "run")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.Mkdir(sockets, 0o700))
	require.NoError(t, os.Chmod(sockets, socketMode))
	socket := filepath.Join(sockets, "s")
	require.NoError(t, os.WriteFile(filepath.Join(dir, AddressFile), []byte(socket), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, SecretFile(testID)), []byte("hidden"), 0o600))

	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	lines := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			close(lines)
			return
		}
		defer func() { _ = conn.Close() }()
		// The pipe may close without a word, which Windows can miss.
		reader := bufio.NewReader(reread.Conn(conn))
		line, _ := reader.ReadString('\n')
		lines <- line
		_, _ = io.WriteString(conn, answer)
		// Answers a call once it has it, and stays until the pipe leaves.
		if len(then) > 0 {
			_, _ = reader.ReadString('\n')
			_, _ = io.WriteString(conn, then[0])
			_, _ = io.Copy(io.Discard, reader)
		}
	}()
	return config, lines
}

func TestExitCodes(t *testing.T) {
	t.Setenv(Switch, "1")
	for _, test := range []struct {
		name, answer string
		code         int
		said         string
	}{
		{"unknown", "no " + CodeUnknown + " who are you\n", ExitNotConnected, "who are you"},
		{"paused", "no " + CodePaused + " paused by you\n", ExitNotConnected, "paused by you"},
		{"consent", "no " + CodeConsent + " agree again\n", ExitNotConnected, "agree again"},
		{"busy", "no " + CodeBusy + " later\n", ExitFailed, "later"},
		{"closed without an answer", "", ExitFailed, "busy or closing"},
		{"accepted, then gone", Accepted, ExitFailed, "ended the connection"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, greeted := app(t, test.answer, 0o700)
			in, keepOpen := io.Pipe()
			defer func() { _ = keepOpen.Close() }()
			var said bytes.Buffer
			assert.Equal(t, test.code, Run(config, testID, in, io.Discard, &said))
			assert.Contains(t, said.String(), test.said)
			assert.Contains(t, <-greeted, `"secret":"hidden"`)
		})
	}
}

func TestNothingIsReadOrSentWithoutAReason(t *testing.T) {
	var said bytes.Buffer
	run := func(config, id string) int { return Run(config, id, strings.NewReader(""), io.Discard, &said) }

	t.Setenv(Switch, "")
	assert.Equal(t, ExitNotConnected, run(t.TempDir(), testID))

	t.Setenv(Switch, "1")
	for _, id := range []string{"", "c../../x", "CABCDEF", "cabcdef/.."} {
		assert.Equal(t, ExitUsage, run(t.TempDir(), id), id)
	}
	assert.Equal(t, ExitNotConnected, run(t.TempDir(), testID), "no secret")

	config := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(config, Folder), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(config, Folder, SecretFile(testID)), []byte("hidden"), 0o600))
	assert.Equal(t, ExitNotRunning, run(config, testID), "no address")
	assert.NotContains(t, said.String(), "hidden")
}

// A crashed CullSnap leaves its address. If that is in the temporary folder,
// somebody else may listen there by now.
func TestTheSecretIsNotSentIntoAFolderOthersCanEnter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folders of Windows inherit the rights of the user's profile")
	}
	t.Setenv(Switch, "1")
	config, greeted := app(t, Accepted, 0o755)
	var said bytes.Buffer
	assert.Equal(t, ExitFailed, Run(config, testID, strings.NewReader(""), io.Discard, &said))
	assert.Contains(t, said.String(), "not in a private folder")
	select {
	case line := <-greeted:
		t.Fatalf("sent %q", line)
	default:
	}
}

func TestTheSecretIsNotSentToAPeerThatIsNotTrusted(t *testing.T) {
	t.Setenv(Switch, "1")
	real := samePeer
	samePeer = func(net.Conn) error { return errors.New("another user") }
	t.Cleanup(func() { samePeer = real })

	config, greeted := app(t, Accepted, 0o700)
	var said bytes.Buffer
	assert.Equal(t, ExitFailed, Run(config, testID, strings.NewReader(""), io.Discard, &said))
	assert.Empty(t, <-greeted)
}

// A script closes its end as soon as it has written its calls.
func TestAnswersAreWaitedFor(t *testing.T) {
	t.Setenv(Switch, "1")
	limit := lastAnswers
	lastAnswers = 500 * time.Millisecond
	t.Cleanup(func() { lastAnswers = limit })
	const call = `{"jsonrpc":"2.0","id":7,"method":"tools/call"}` + "\n"
	// With the greeting's answer in one piece, which the pipe must not drop.
	const early = `{"method":"notifications/tools/list_changed"}` + "\n"
	for _, test := range []struct {
		name, answer string
		code         int
	}{
		{"answered", `{"id":7,"result":{}}` + "\n", ExitDone},
		{"not answered", `{"id":8,"result":{}}` + "\n", ExitFailed},
	} {
		for _, input := range []string{call, strings.TrimSuffix(call, "\n")} {
			t.Run(test.name, func(t *testing.T) {
				config, _ := app(t, Accepted+early, 0o700, test.answer)
				var out, said bytes.Buffer
				assert.Equal(t, test.code, Run(config, testID, strings.NewReader(input), &out, &said), said.String())
				if test.code == ExitDone {
					assert.Equal(t, early+test.answer, out.String())
				}
			})
		}
	}
}

func TestWhichCallsWait(t *testing.T) {
	calls := newPending()
	w := &lines{note: func(line []byte) { calls.note(line, true) }}
	_, err := w.Write([]byte("{\"id\":1,\"method\":\"a\"}\n{\"method\":\"notify\"}\nrubbish\n{\"id\":\"1\",\"met"))
	require.NoError(t, err)
	assert.Equal(t, 1, calls.count())
	_, err = w.Write([]byte("hod\":\"b\"}\n"))
	require.NoError(t, err)
	assert.Equal(t, 2, calls.count())
	calls.note([]byte(`{"id":1,"method":"ping"}`), false)
	assert.Equal(t, 2, calls.count(), "a request of the app is no answer")
	calls.note([]byte(`{"id":1,"result":{}}`), false)
	calls.note([]byte(`{"method":"notifications/cancelled","params":{"requestId":"1"}}`), true)
	assert.Zero(t, calls.count())
}
