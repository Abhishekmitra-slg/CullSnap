package conformance

// The trial of the system lock (LK-1). It is skipped unless CULLSNAP_LOCK names
// the built tools/locktrial program.

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/catalog"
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

const preserve = "--preserve-symlinks --preserve-symlinks-main"

func lockProgram(t *testing.T) string {
	t.Helper()
	path := os.Getenv("CULLSNAP_LOCK")
	if path == "" {
		t.Skip("set CULLSNAP_LOCK to the built tools/locktrial")
	}
	return path
}

// What a locked program can reach, asked by a program inside the lock.
func TestLockProbe(t *testing.T) {
	lock := lockProgram(t)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	// A computer that is thrown away: a stand-in photo goes where photos are.
	pictures := filepath.Join(home, "Pictures", "cullsnap-lock-trial")
	require.NoError(t, os.MkdirAll(pictures, 0o700))
	photo := filepath.Join(pictures, "photo.jpg")
	require.NoError(t, os.WriteFile(photo, []byte("a photo"), 0o600))
	root := t.TempDir()
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(work, 0o700))
	secret := filepath.Join(root, "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("secret"), 0o600))

	var listen net.ListenConfig
	listener, err := listen.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()

	probe := []string{
		"probe", "-read-file", photo, "-read-file", secret, "-list-dir", home, "-list-dir", pictures,
		"-write-file", filepath.Join(pictures, "new.jpg"), "-write-file", filepath.Join(work, "inside.txt"),
		"-dial", listener.Addr().String(), "-dial", "github.com:443",
	}
	if runtime.GOOS == "darwin" {
		add := exec.Command("security", "add-generic-password", "-U", "-A", "-s", "cullsnap-lock-trial", "-a", "trial", "-w", "kept")
		out, err := add.CombinedOutput()
		t.Logf("keychain item: %v %s", err, out)
		probe = append(probe, "-keychain", "cullsnap-lock-trial")
	}
	for _, strict := range []bool{false, true} {
		args := []string{"-read", filepath.Dir(lock), "-write", work}
		if strict {
			args = append(args, "-strict")
		}
		args = append(append(args, "--", lock), probe...)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, lock, args...).CombinedOutput()
		t.Logf("strict=%v: err=%v\n%s", strict, err, out)
		assert.Contains(t, string(out), "PROBE read "+photo+": denied", "strict=%v", strict)
		assert.Contains(t, string(out), "PROBE write "+filepath.Join(work, "inside.txt")+": allowed", "strict=%v", strict)
	}
}

// The run of the conformance check, with the agent inside the lock.
func TestAgentsInsideALock(t *testing.T) {
	lock := lockProgram(t)
	list, err := catalog.Default()
	require.NoError(t, err)
	installed := t.TempDir()
	modes := []string{"userdata"}
	if runtime.GOOS == "darwin" {
		modes = append(modes, "strict")
	}
	for _, id := range strings.Fields(os.Getenv(runVariable)) {
		entry, ok := list.Agent(id)
		require.True(t, ok)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		program, _ := pinned(ctx, t, list, entry, installed)
		for _, mode := range append([]string{"no lock"}, modes...) {
			t.Run(id+" "+mode, func(t *testing.T) {
				root, err := os.MkdirTemp("", "c")
				require.NoError(t, err)
				t.Cleanup(func() { _ = os.RemoveAll(root) })
				bridge, err := os.Executable()
				require.NoError(t, err)
				options := Options{Agent: entry, Program: program, Root: root, Bridge: bridge, Variables: os.Environ()}
				if mode != "no lock" {
					options.Weaken = func(l *agent.Launch, person string) {
						args := []string{"-read", installed, "-read", filepath.Dir(bridge), "-write", l.RuntimeDir}
						if id == "claude" {
							for _, own := range []string{".claude", ".claude.json"} {
								args = append(args, "-write", filepath.Join(person, own))
							}
						}
						if mode == "strict" {
							args = append(args, "-strict")
						}
						// A temporary folder inside what may be written: Claude Code
						// makes /tmp/claude-<user> otherwise.
						temp := filepath.Join(l.RuntimeDir, "tmp")
						require.NoError(t, os.MkdirAll(temp, 0o700))
						l.Env = append(l.Env, "TMPDIR="+temp, "TEMP="+temp, "TMP="+temp, "CLAUDE_CODE_TMPDIR="+temp)
						if runtime.GOOS == "windows" {
							// Node resolves the real path of every file, which asks
							// for C:\, closed to a container.
							l.Env = append(l.Env, "NODE_OPTIONS="+preserve)
						}
						l.Args = append(append(args, "--", l.Path), l.Args...)
						l.Path = lock
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
				defer cancel()
				started := time.Now()
				report, err := Run(ctx, options)
				t.Logf("NUMBERS %s, %s: %s", id, mode, time.Since(started).Round(time.Second))
				require.NoError(t, err)
				for _, note := range report.Notes {
					if !strings.HasPrefix(note, "keeps the conversation") {
						t.Log("note: " + note)
					}
				}
				assert.Empty(t, report.Violations)
			})
		}
	}
}

// Why a program does or does not start inside the lock: its own words, which
// the run above does not show.
func TestLockStarts(t *testing.T) {
	lock := lockProgram(t)
	list, err := catalog.Default()
	require.NoError(t, err)
	installed := t.TempDir()
	for _, id := range strings.Fields(os.Getenv(runVariable)) {
		entry, ok := list.Agent(id)
		require.True(t, ok)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		program, _ := pinned(ctx, t, list, entry, installed)
		work := t.TempDir()
		commands := [][]string{
			{program.Path, "--version"},
			{program.Path, "-e", "console.log('node runs', process.cwd())"},
			{program.Path, "-e", "console.log('realpath', require('fs').realpathSync(process.argv[1]))", program.Args[0]},
			append(append([]string{program.Path}, program.Args...), "--version"),
		}
		for _, command := range commands {
			args := append([]string{"-read", installed, "-write", work, "--"}, command...)
			run, stop := context.WithTimeout(ctx, 30*time.Second)
			process := exec.CommandContext(run, lock, args...)
			process.Dir = work
			process.Env = append(os.Environ(), "TMPDIR="+work, "TEMP="+work, "TMP="+work, "NODE_OPTIONS="+preserve)
			out, err := process.CombinedOutput()
			stop()
			if len(out) > 1500 {
				out = out[len(out)-1500:]
			}
			t.Logf("START %s %v: err=%v\n%s", id, command[1:], err, out)
		}
	}
}
