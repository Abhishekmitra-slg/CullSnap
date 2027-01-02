package pipe

import (
	"bytes"
	"cullsnap/internal/applock"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listening makes configDir look like that of a running CullSnap.
func listening(t *testing.T, configDir string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "cs") // short: a socket's path has little room
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	require.NoError(t, os.WriteFile(filepath.Join(configDir, Folder, AddressFile), []byte(ln.Addr().String()), 0o600))
}

func TestOpen(t *testing.T) {
	t.Setenv(Switch, "1")
	config := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(config, Folder), 0o700))
	self, err := os.Executable()
	require.NoError(t, err)
	require.NoError(t, NoteApp(config, self))

	oldStart, oldWait := startApp, openWait
	t.Cleanup(func() { startApp, openWait = oldStart, oldWait })
	openWait = 300 * time.Millisecond
	var started atomic.Int32
	// An app that comes up without taking connections, as with none switched on.
	app := func(string, []string) error {
		started.Add(1)
		// A real app takes a moment before it holds the lock. Without one, two
		// that did not wait for each other would not be noticed.
		time.Sleep(50 * time.Millisecond)
		release, err := applock.Hold(filepath.Join(config, applock.Name))
		if err == nil {
			t.Cleanup(func() { require.NoError(t, release()) })
		}
		return err
	}
	startApp = func(string, []string) error { started.Add(1); return nil }
	run := func(args ...string) (int, string, string) {
		var out, said bytes.Buffer
		code := Command(config, "v1", args, Terminal{}, nil, &out, &said)
		return code, out.String(), said.String()
	}

	code, _, said := run("open")
	assert.Equal(t, ExitNotRunning, code)
	assert.Contains(t, said, "not there")

	started.Store(0)
	startApp = app
	// Two at once start one app.
	var both sync.WaitGroup
	for range 2 {
		both.Add(1)
		go func() {
			defer both.Done()
			code, _, said := run("open")
			assert.Equal(t, ExitNotRunning, code)
			assert.Contains(t, said, "takes no commands")
		}()
	}
	both.Wait()
	assert.EqualValues(t, 1, started.Load())

	listening(t, config)
	code, out, said := run("open")
	require.Equal(t, ExitDone, code, said)
	assert.Contains(t, out, "running")
	assert.EqualValues(t, 1, started.Load(), "never a second app")

	code, _, said = run("open", "/some/folder")
	assert.Equal(t, ExitUsage, code)
	assert.Contains(t, said, "folder")

	t.Setenv(Switch, "")
	code, _, _ = run("open")
	assert.Equal(t, ExitNotConnected, code)
	assert.EqualValues(t, 1, started.Load())
}

func TestWhatOpensTheApp(t *testing.T) {
	env := func(key string) string { return map[string]string{Switch: "1"}[key] }
	name, args := appCommand("darwin", "/Applications/CullSnap.app/Contents/MacOS/CullSnap", env)
	assert.Equal(t, "/usr/bin/open", name)
	assert.Equal(t, []string{"--env", Switch + "=1", "/Applications/CullSnap.app"}, args)

	// A test or a script that set its own data folder must not open the app on
	// the real one.
	dataDir := func(key string) string { return map[string]string{"CULLSNAP_DATA_DIR": "/tmp/data"}[key] }
	_, args = appCommand("darwin", "/Applications/CullSnap.app/Contents/MacOS/CullSnap", dataDir)
	assert.Equal(t, []string{"--env", "CULLSNAP_DATA_DIR=/tmp/data", "/Applications/CullSnap.app"}, args)

	name, args = appCommand("linux", "/opt/CullSnap", env)
	assert.Equal(t, "/opt/CullSnap", name)
	assert.Empty(t, args)
}

// The app goes on after `cullsnap` has ended, and holds none of its pipes.
func TestTheAppIsStartedOnItsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "app")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\npwd > ran\n"), 0o700))
	require.NoError(t, start(script, nil))
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "ran"))
		return err == nil && len(data) > 0
	}, 10*time.Second, 20*time.Millisecond)
	assert.Error(t, start(filepath.Join(dir, "missing"), nil))
}

func TestOnlyATerminalHasAWidth(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "f"))
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	assert.Zero(t, columns(file))
}

// No test may start an app by accident: the program that would be started is the
// test itself, which would start the next one.
func TestMain(m *testing.M) {
	startApp = func(string, []string) error { return errors.New("a test tried to start the app") }
	os.Exit(m.Run())
}
