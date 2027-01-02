package toolserver

import (
	"bufio"
	"context"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/logger"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asBridge makes the test binary behave as CullSnap does when an agent starts it.
const asBridge = "CULLSNAP_TEST_AS_BRIDGE"

func TestMain(m *testing.M) {
	// On Linux the test's own program is what locks itself and becomes another.
	if code, ran := lock.Main(os.Args); ran {
		os.Exit(code)
	}
	if os.Getenv(asBridge) != "" {
		if code, ran := bridge.Main(os.Args); ran {
			os.Exit(code)
		}
	}
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// shortDir returns a folder whose path leaves room for a socket's name, which
// t.TempDir does not on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func echo(_ context.Context, conn io.ReadWriteCloser) { _, _ = io.Copy(conn, conn) }

func listen(t *testing.T, runtimeDir string, handler Handler) *Listener {
	t.Helper()
	l, err := Listen(runtimeDir, handler)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, l.Close()) })
	return l
}

// dial connects, sends greeting and returns the answer, which is empty when refused.
func dial(t *testing.T, l *Listener, greeting string) (net.Conn, string) {
	t.Helper()
	conn, err := net.Dial("unix", l.path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(15*time.Second)))
	_, _ = io.WriteString(conn, greeting)
	answer := make([]byte, len(bridge.Accepted))
	n, _ := io.ReadFull(conn, answer)
	return conn, string(answer[:n])
}

func good(l *Listener) string { return `{"v":1,"secret":"` + l.secret + `"}` + "\n" }

func TestGreeting(t *testing.T) {
	l := listen(t, shortDir(t), echo)
	tests := []struct {
		name, greeting string
		accepted       bool
	}{
		{"right", good(l), true},
		{"wrong secret", `{"v":1,"secret":"nope"}` + "\n", false},
		{"no secret", `{"v":1}` + "\n", false},
		{"another version", strings.Replace(good(l), `"v":1`, `"v":2`, 1), false},
		{"not JSON", "hello\n", false},
		{"too long", strings.Repeat("a", maxHello+1) + "\n", false},
		{"more than the greeting", good(l) + "{}\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, answer := dial(t, l, tt.greeting)
			assert.Equal(t, tt.accepted, answer == bridge.Accepted, "answer %q", answer)
		})
	}
	log, err := os.ReadFile(logger.LogPath)
	require.NoError(t, err)
	assert.NotContains(t, string(log), l.secret)
}

func TestSlowGreetingIsDropped(t *testing.T) {
	l := listen(t, shortDir(t), echo)
	begin := time.Now()
	_, answer := dial(t, l, `{"v":1,`)
	assert.Empty(t, answer)
	assert.GreaterOrEqual(t, time.Since(begin), helloTimeout-time.Second)
	assert.Less(t, time.Since(begin), helloTimeout+5*time.Second)
}

func TestTooManyRefusalsEndTheListener(t *testing.T) {
	l := listen(t, shortDir(t), echo)
	// Connections that say nothing are not counted.
	for range maxRefusals + 1 {
		conn, err := net.Dial("unix", l.path)
		require.NoError(t, err)
		require.NoError(t, conn.Close())
	}
	// The silent ones may still fill the places for unread greetings for a moment.
	var open net.Conn
	require.Eventually(t, func() bool {
		var answer string
		open, answer = dial(t, l, good(l))
		return answer == bridge.Accepted
	}, 5*time.Second, 10*time.Millisecond)

	for range maxRefusals {
		_, refused := dial(t, l, "wrong\n")
		assert.Empty(t, refused)
	}
	select {
	case <-l.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the listener is still open")
	}
	require.ErrorIs(t, l.Err(), ErrTooManyRefusals)
	_, err := open.Read(make([]byte, 1))
	assert.Error(t, err, "open connections must be closed too")
	_, err = net.Dial("unix", l.path)
	assert.Error(t, err)
}

func TestConnectionLimit(t *testing.T) {
	l := listen(t, shortDir(t), echo)
	var open []net.Conn
	for range maxConnections {
		conn, answer := dial(t, l, good(l))
		require.Equal(t, bridge.Accepted, answer)
		open = append(open, conn)
	}
	_, answer := dial(t, l, good(l))
	assert.Empty(t, answer, "one more than the limit")

	require.NoError(t, open[0].Close())
	assert.Eventually(t, func() bool {
		conn, answer := dial(t, l, good(l))
		_ = conn.Close()
		return answer == bridge.Accepted
	}, 5*time.Second, 20*time.Millisecond, "a closed connection frees its place")
	require.NoError(t, l.Err())
}

func TestCloseEndsHandlersAndRemovesTheSocket(t *testing.T) {
	ended := make(chan struct{})
	l, err := Listen(shortDir(t), func(ctx context.Context, _ io.ReadWriteCloser) {
		<-ctx.Done()
		close(ended)
	})
	require.NoError(t, err)
	_, answer := dial(t, l, good(l))
	require.Equal(t, bridge.Accepted, answer)

	require.NoError(t, l.Close())
	select {
	case <-ended:
	default:
		t.Fatal("Close returned before the handler ended")
	}
	assert.NoFileExists(t, l.path)
	assert.NoError(t, l.Err())
	assert.NoError(t, l.Close(), "closing twice is harmless")
}

func TestAPanicInAHandlerEndsOnlyItsConnection(t *testing.T) {
	l := listen(t, shortDir(t), func(context.Context, io.ReadWriteCloser) { panic("broken") })
	conn, answer := dial(t, l, good(l))
	require.Equal(t, bridge.Accepted, answer)
	_, err := conn.Read(make([]byte, 1))
	assert.Error(t, err)
	_, answer = dial(t, l, good(l))
	assert.Equal(t, bridge.Accepted, answer)
}

func TestSocketPlace(t *testing.T) {
	t.Run("in the runtime folder", func(t *testing.T) {
		runtimeDir := shortDir(t)
		l := listen(t, runtimeDir, echo)
		assert.Equal(t, filepath.Join(runtimeDir, socketDir), filepath.Dir(l.path))
		assert.Empty(t, l.tempDir)
	})
	fallback := func(t *testing.T, runtimeDir string) {
		t.Helper()
		l, err := Listen(runtimeDir, echo)
		require.NoError(t, err)
		require.NotEmpty(t, l.tempDir)
		assert.LessOrEqual(t, len(l.path), maxSocketPath)
		_, answer := dial(t, l, good(l))
		assert.Equal(t, bridge.Accepted, answer)
		require.NoError(t, l.Close())
		assert.NoDirExists(t, l.tempDir)
	}
	t.Run("path too long", func(t *testing.T) {
		fallback(t, filepath.Join(shortDir(t), strings.Repeat("d", maxSocketPath)))
	})
	t.Run("folder can't be made", func(t *testing.T) {
		file := filepath.Join(shortDir(t), "file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		fallback(t, file)
	})
	t.Run("folder open to others", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("file modes mean nothing on Windows")
		}
		runtimeDir := shortDir(t)
		require.NoError(t, os.Mkdir(filepath.Join(runtimeDir, socketDir), 0o700))
		require.NoError(t, os.Chmod(filepath.Join(runtimeDir, socketDir), 0o755))
		fallback(t, runtimeDir)
	})
	t.Run("folder is a link", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs rights to make links")
		}
		runtimeDir := shortDir(t)
		require.NoError(t, os.Symlink(shortDir(t), filepath.Join(runtimeDir, socketDir)))
		fallback(t, runtimeDir)
	})
}

func TestRemoveLeftovers(t *testing.T) {
	require.NoError(t, RemoveLeftovers(filepath.Join(shortDir(t), "none")))

	runtimeDir := shortDir(t)
	live := listen(t, runtimeDir, echo)
	dir := filepath.Join(runtimeDir, socketDir)
	// What a crash leaves: a socket nobody listens on.
	dead := filepath.Join(dir, "0123abcd.sock")
	ln, err := net.Listen("unix", dead)
	require.NoError(t, err)
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	require.NoError(t, ln.Close())
	other := filepath.Join(dir, "engine-1.json")
	require.NoError(t, os.WriteFile(other, nil, 0o600))

	require.NoError(t, RemoveLeftovers(runtimeDir))

	assert.NoFileExists(t, dead)
	assert.FileExists(t, other)
	_, answer := dial(t, live, good(live))
	assert.Equal(t, bridge.Accepted, answer, "another CullSnap's socket must stay")
}

func specCommand(spec ServerSpec, program string, extra ...string) *exec.Cmd {
	cmd := exec.Command(program, spec.Args...)
	cmd.Env = append(os.Environ(), extra...)
	for _, v := range spec.Env {
		cmd.Env = append(cmd.Env, v.Name+"="+v.Value)
	}
	return cmd
}

// roundTrip starts program as an agent would and checks that bytes come back unchanged.
func roundTrip(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var errOutput strings.Builder
	cmd.Stderr = &errOutput
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill() }()

	// Larger than any buffer between the two, with line ends Windows must not change.
	message := strings.Repeat("ü{}\n", 1<<19) + "end\n"
	go func() { _, _ = io.WriteString(in, message) }()
	got := make([]byte, len(message))
	_, err = io.ReadFull(bufio.NewReader(out), got)
	require.NoError(t, err, errOutput.String())
	assert.True(t, message == string(got), "the bytes changed on the way")

	require.NoError(t, in.Close())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		require.NoError(t, err, errOutput.String())
	case <-time.After(10 * time.Second):
		t.Fatal("the bridge did not end with its input")
	}
}

func TestBridgeProcess(t *testing.T) {
	self, err := os.Executable()
	require.NoError(t, err)
	l := listen(t, shortDir(t), echo)
	spec := l.Spec(self)
	assert.Equal(t, "cullsnap", spec.Name)
	assert.Equal(t, []string{"--agent-bridge"}, spec.Args)

	roundTrip(t, specCommand(spec, self, asBridge+"=1"))
}

// TestPackagedBridge starts the built app as agents will, from a folder whose
// name has spaces and letters of other languages. CI runs it after its release build.
func TestPackagedBridge(t *testing.T) {
	built := os.Getenv("CULLSNAP_TEST_BRIDGE_APP")
	if built == "" {
		t.Skip("set CULLSNAP_TEST_BRIDGE_APP to the built program")
	}
	dir := filepath.Join(shortDir(t), "Prögram Files", "日本")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	program := filepath.Join(dir, "CullSnap"+filepath.Ext(built))
	data, err := os.ReadFile(built)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(program, data, 0o755))

	l := listen(t, shortDir(t), echo)
	dataDir := filepath.Join(shortDir(t), "data")
	roundTrip(t, specCommand(l.Spec(program), program, "CULLSNAP_DATA_DIR="+dataDir))
	assert.NoDirExists(t, dataDir, "the bridge touched the data folder")

	// An installed assistant starts the bridge inside the system's lock, where
	// the built program has to load the window's libraries all the same.
	if lock.Available() {
		reached := l
		rules := lock.Rules{Read: []string{dir}, Write: []string{shortDir(t)}}
		if lock.NoLocalSockets {
			var err error
			reached, err = ListenLoopback(echo)
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, reached.Close()) })
		} else {
			rules.SocketDir = filepath.Dir(l.path)
		}
		spec := reached.Spec(program)
		path, args, err := lock.Command(rules, program, spec.Args)
		require.NoError(t, err)
		spec.Args = args
		roundTrip(t, specCommand(spec, path, "CULLSNAP_DATA_DIR="+dataDir))
		assert.NoDirExists(t, dataDir, "the locked bridge touched the data folder")
	}

	spec := l.Spec(program)
	spec.Env[1].Value = "wrong"
	cmd := specCommand(spec, program, "CULLSNAP_DATA_DIR="+dataDir)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.Output()
	assert.Error(t, err, "a wrong secret must be refused")
	assert.Empty(t, out)
}
