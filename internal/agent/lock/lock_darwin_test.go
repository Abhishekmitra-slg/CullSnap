package lock

import (
	"bytes"
	"context"
	"cullsnap/internal/hiddenexec"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// helper makes the test's own program do what no program of the system can do
// inside the lock.
const helper = "-lock-test-helper"

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == helper {
		switch os.Args[2] {
		case "sleep":
			time.Sleep(10 * time.Minute)
		case "environment":
			pid, err := strconv.Atoi(os.Args[3])
			if err != nil {
				fmt.Println(err)
				break
			}
			// The same data has two names.
			for _, name := range []string{"kern.procargs2", "kern.procargs"} {
				variables, err := unix.SysctlRaw(name, pid)
				fmt.Println(name+" has the secret:", strings.Contains(string(variables), "LOCKTESTSECRET"), err)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// These run the system's own sandbox, so only a Mac can run them.
func TestTheSystemHoldsTheLock(t *testing.T) {
	require.True(t, Available())
	outside, inside, work := t.TempDir(), t.TempDir(), t.TempDir()
	photo := filepath.Join(outside, "Zoë's (photo).txt")
	own := filepath.Join(inside, "program.txt")
	require.NoError(t, os.WriteFile(photo, []byte("the photo"), 0o600))
	require.NoError(t, os.WriteFile(own, []byte("its own"), 0o600))
	rules := Rules{Read: []string{inside}, Write: []string{work}}

	run := func(program string, args ...string) (string, error) {
		path, wrapped, err := Command(rules, program, args)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := hiddenexec.CommandContext(ctx, path, wrapped...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run("/bin/cat", own)
	require.NoError(t, err, out)
	assert.Equal(t, "its own", out)

	out, err = run("/bin/cat", photo)
	require.Error(t, err)
	assert.NotContains(t, out, "the photo")

	_, err = run("/bin/sh", "-c", `echo x > "$1"`, "sh", filepath.Join(outside, "new.txt"))
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(outside, "new.txt"))

	out, err = run("/bin/sh", "-c", "echo x > made.txt")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(work, "made.txt"))

	// Neither another program nor launchd does it for the locked one.
	marker := filepath.Join(outside, "escaped")
	script := filepath.Join(work, "escape.command")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ntouch \""+marker+"\"\n"), 0o700)) //nolint:gosec // A script of the test's own, which has to run.
	_, _ = run("/usr/bin/open", script)
	_, _ = run("/bin/launchctl", "submit", "-l", "cullsnap.locktest", "--", "/usr/bin/touch", marker)
	time.Sleep(5 * time.Second)
	_, _ = run("/bin/launchctl", "remove", "cullsnap.locktest")
	assert.NoFileExists(t, marker)
}

// Each way out is taken without the lock first: one that fails there too would
// prove nothing about the lock.
func TestWhatTheLockCloses(t *testing.T) {
	self, err := os.Executable()
	require.NoError(t, err)
	outside, work := t.TempDir(), t.TempDir()
	photo := filepath.Join(outside, "SECRETPHOTO.jpg")
	require.NoError(t, os.WriteFile(photo, []byte("the photo"), 0o600))
	rules := Rules{Read: []string{filepath.Dir(self)}, Write: []string{work}}

	run := func(locked bool, name string, args ...string) string {
		if locked {
			var err error
			name, args, err = Command(rules, name, args)
			require.NoError(t, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := hiddenexec.CommandContext(ctx, name, args...)
		cmd.Dir, cmd.WaitDelay = work, time.Second
		out, err := cmd.CombinedOutput()
		t.Logf("locked=%v %s: %v %.300s", locked, filepath.Base(name), err, out)
		return string(out)
	}
	// sleeper starts a program outside the lock; ended is closed when it is gone.
	sleeper := func() (pid string, ended chan struct{}) {
		cmd := hiddenexec.CommandContext(context.Background(), self, helper, "sleep")
		cmd.Env = append(os.Environ(), "API_TOKEN=LOCKTESTSECRET")
		require.NoError(t, cmd.Start())
		ended = make(chan struct{})
		go func() { _ = cmd.Wait(); close(ended) }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		time.Sleep(time.Second)
		return strconv.Itoa(cmd.Process.Pid), ended
	}
	word := func(locked bool) string { return map[bool]string{false: "free", true: "locked"}[locked] }

	const domain = "com.cullsnap.locktest"
	t.Cleanup(func() { run(false, "/usr/bin/defaults", "delete", domain) })

	ways := map[string]func(t *testing.T, locked bool) (gotOut bool){
		"another program's settings, written": func(_ *testing.T, locked bool) bool {
			run(locked, "/usr/bin/defaults", "write", domain, word(locked), "CHANGED")
			return strings.Contains(run(false, "/usr/bin/defaults", "read", domain), word(locked))
		},
		"another program's settings, read": func(_ *testing.T, locked bool) bool {
			run(false, "/usr/bin/defaults", "write", domain, "token", "SECRETSETTING")
			return strings.Contains(run(locked, "/usr/bin/defaults", "read", domain, "token"), "SECRETSETTING")
		},
		"a signal": func(_ *testing.T, locked bool) bool {
			pid, ended := sleeper()
			run(locked, "/bin/sh", "-c", `kill -TERM "$1"`, "sh", pid)
			select {
			case <-ended:
				return true
			case <-time.After(3 * time.Second):
				return false
			}
		},
		"another program's variables": func(t *testing.T, locked bool) bool {
			pid, _ := sleeper()
			out := run(locked, self, helper, "environment", pid)
			if !locked && !strings.Contains(out, "kern.procargs has the secret: true") {
				t.Log("the older name gives nothing without the lock either; its rule stays")
			}
			return strings.Contains(out, "has the secret: true")
		},
		"a socket of another program": func(t *testing.T, locked bool) bool {
			// Short, because a socket's path is bounded.
			dir, err := os.MkdirTemp("/tmp", "l")
			require.NoError(t, err)
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			listener, err := net.Listen("unix", filepath.Join(dir, "s"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = listener.Close() })
			go func() {
				for {
					c, err := listener.Accept()
					if err != nil {
						return
					}
					_, _ = c.Write([]byte("SECRETSOCKET"))
					_ = c.Close()
				}
			}()
			return strings.Contains(run(locked, "/usr/bin/nc", "-w", "3", "-U", filepath.Join(dir, "s")), "SECRETSOCKET")
		},
		"a hard link to a photo": func(_ *testing.T, locked bool) bool {
			link := filepath.Join(work, "link-"+word(locked))
			run(locked, "/bin/ln", photo, link)
			_, err := os.Lstat(link)
			return err == nil
		},
		"a job of launchd": func(t *testing.T, locked bool) bool {
			label := "cullsnap.locktest." + word(locked)
			marker := filepath.Join(outside, "marker-"+word(locked))
			plist := filepath.Join(work, label+".plist")
			require.NoError(t, os.WriteFile(plist, fmt.Appendf(nil, `<?xml version="1.0"?><plist version="1.0"><dict>`+
				`<key>Label</key><string>%s</string><key>RunAtLoad</key><true/><key>ProgramArguments</key>`+
				`<array><string>/usr/bin/touch</string><string>%s</string></array></dict></plist>`, label, marker), 0o600))
			domain := "gui/" + strconv.Itoa(os.Getuid())
			run(locked, "/bin/launchctl", "bootstrap", domain, plist)
			time.Sleep(3 * time.Second)
			run(false, "/bin/launchctl", "bootout", domain+"/"+label)
			_, err := os.Stat(marker)
			return err == nil
		},
	}
	ways["another terminal"] = func(t *testing.T, locked bool) bool {
		master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
		require.NoError(t, err)
		t.Cleanup(func() { _ = master.Close() })
		// What is written has to be read, or the writer is held at its end.
		go func() { _, _ = io.Copy(io.Discard, master) }()
		var name [128]byte
		ioctl := func(request, value uintptr) {
			_, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), request, value) //nolint:staticcheck // Only this makes a terminal without cgo.
			require.Zero(t, errno)
		}
		ioctl(unix.TIOCPTYGRANT, 0)
		ioctl(unix.TIOCPTYUNLK, 0)
		// The address is made in the call itself, so that it can't move before it.
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))) //nolint:staticcheck,gosec // The system fills the name.
		require.Zero(t, errno)
		terminal := string(name[:bytes.IndexByte(name[:], 0)])
		// Held open, as the person's terminal is.
		held, err := os.OpenFile(terminal, os.O_RDWR|unix.O_NOCTTY, 0)
		require.NoError(t, err)
		t.Cleanup(func() { _ = held.Close() })
		out := run(locked, "/bin/sh", "-c", `echo x > "$1" && echo reached`, "sh", terminal)
		return strings.Contains(out, "reached")
	}
	// These two touch what a person at this Mac is using, so only CI runs them.
	if os.Getenv("CI") != "" {
		ways["the clipboard"] = func(_ *testing.T, locked bool) bool {
			run(false, "/bin/sh", "-c", "printf SECRETCLIP | pbcopy")
			return strings.Contains(run(locked, "/usr/bin/pbpaste"), "SECRETCLIP")
		}
		ways["the Finder"] = func(_ *testing.T, locked bool) bool {
			script := `tell application "Finder" to get name of every file of (POSIX file "` + outside + `" as alias)`
			return strings.Contains(run(locked, "/usr/bin/osascript",
				"-e", "with timeout of 20 seconds", "-e", script, "-e", "end timeout"), "SECRETPHOTO")
		}
	}

	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			require.True(t, way(t, false), "it fails without the lock too")
			assert.False(t, way(t, true), "the lock leaves it open")
		})
	}
}
