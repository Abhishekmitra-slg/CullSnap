package lock

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"fmt"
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

// helper makes the test's own program do what no program of the system can do.
const helper = "-lock-test-helper"

// setupRing asks for an io_uring, which can make sockets past the filter.
func setupRing() error {
	var params [120]byte
	ring, _, errno := unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(unsafe.Pointer(&params[0])), 0) //nolint:gosec // The system's way to pass it.
	if errno != 0 {
		return errno
	}
	return unix.Close(int(ring))
}

// The test's own program is CullSnap here: it locks itself and becomes another.
func TestMain(m *testing.M) {
	if code, ran := Main(os.Args); ran {
		os.Exit(code)
	}
	if len(os.Args) > 2 && os.Args[1] == helper {
		switch os.Args[2] {
		case "sleep":
			time.Sleep(10 * time.Minute)
		case "datagrams":
			pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
			if err == nil {
				_, _ = unix.Close(pair[0]), unix.Close(pair[1])
				fmt.Println("made")
			}
			fmt.Println(err)
		case "uring":
			if err := setupRing(); err == nil {
				fmt.Println("made")
			} else {
				fmt.Println(err)
			}
		case "descriptor":
			number, err := strconv.Atoi(os.Args[3])
			if err == nil {
				content := make([]byte, 64)
				var n int
				n, err = unix.Read(number, content)
				fmt.Println(string(content[:max(n, 0)]))
			}
			fmt.Println(err)
		case "connect":
			var dialer net.Dialer
			c, err := dialer.DialContext(context.Background(), "unix", os.Args[3])
			if err == nil {
				_ = c.Close()
				fmt.Println("connected")
			}
			fmt.Println(err)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTheSystemHoldsTheLock(t *testing.T) {
	if !Available() {
		t.Skip("this kernel has no lock that is enough")
	}
	outside, inside, work := t.TempDir(), t.TempDir(), t.TempDir()
	photo := filepath.Join(outside, "photo.txt")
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

	tries := map[string][]string{
		"read":    {"/bin/cat", photo},
		"list":    {"/bin/ls", outside},
		"write":   {"/bin/sh", "-c", `echo x > "$1"`, "sh", filepath.Join(outside, "new.txt")},
		"empty":   {"/usr/bin/truncate", "-s", "0", photo},
		"remove":  {"/bin/rm", "-f", photo},
		"move":    {"/bin/mv", photo, filepath.Join(work, "moved.txt")},
		"a child": {"/bin/sh", "-c", `/bin/sh -c "cat '$1'"`, "sh", photo},
		// Nor does it reach files through a program outside the lock.
		"another process": {"/bin/ls", "/proc/" + strconv.Itoa(os.Getpid()) + "/root" + outside},
	}
	// What another program was told is closed to it too. Root may read that all
	// the same on new kernels, and the output is dropped: it can hold secrets.
	if os.Geteuid() != 0 {
		tries["environment"] = []string{"/bin/sh", "-c", `cat "$1" > /dev/null`, "sh", "/proc/" + strconv.Itoa(os.Getpid()) + "/environ"}
	}
	for name, try := range tries {
		out, err := run(try[0], try[1:]...)
		assert.Error(t, err, "%s: %s", name, out)
		assert.NotContains(t, out, "the photo", name)
	}
	data, err := os.ReadFile(photo)
	require.NoError(t, err)
	assert.Equal(t, "the photo", string(data))
	assert.NoFileExists(t, filepath.Join(outside, "new.txt"))

	out, err = run("/bin/sh", "-c", "echo x > made.txt && cat made.txt > /dev/null")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(work, "made.txt"))
}

func TestAMissingFolderStartsNothingUnderTheLock(t *testing.T) {
	if !Available() {
		t.Skip("this kernel has no lock that is enough")
	}
	path, args, err := Command(Rules{Read: []string{"/no/such/folder"}}, "/bin/echo", []string{"ran"})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := hiddenexec.CommandContext(ctx, path, args...).CombinedOutput()
	require.Error(t, err)
	assert.NotContains(t, string(out), "ran\n")
}

// Each way out is taken without the lock first: one that fails there too would
// prove nothing about the lock.
func TestWhatTheLockCloses(t *testing.T) {
	if !Available() {
		t.Skip("this kernel has no lock that is enough")
	}
	self, err := os.Executable()
	require.NoError(t, err)
	rules := Rules{Read: []string{filepath.Dir(self)}, Write: []string{t.TempDir()}}
	run := func(locked bool, name string, args ...string) string {
		if locked {
			var err error
			name, args, err = Command(rules, name, args)
			require.NoError(t, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := hiddenexec.CommandContext(ctx, name, args...).CombinedOutput()
		t.Logf("locked=%v %s: %v %.300s", locked, filepath.Base(name), err, out)
		return string(out)
	}
	// sleeper starts a program outside the lock; ended is closed when it is gone.
	sleeper := func() (pid string, ended chan struct{}) {
		cmd := hiddenexec.CommandContext(context.Background(), self, helper, "sleep")
		cmd.Env = []string{"API_TOKEN=LOCKTESTSECRET"}
		require.NoError(t, cmd.Start())
		ended = make(chan struct{})
		go func() { _ = cmd.Wait(); close(ended) }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		time.Sleep(time.Second)
		return strconv.Itoa(cmd.Process.Pid), ended
	}

	ways := map[string]func(locked bool) (gotOut bool){}
	// Root reads it all the same on new kernels.
	if os.Geteuid() != 0 {
		ways["another program's variables"] = func(locked bool) bool {
			pid, _ := sleeper()
			out := run(locked, "/bin/sh", "-c", `grep -c LOCKTESTSECRET "/proc/$1/environ"`, "sh", pid)
			return strings.TrimSpace(out) == "1"
		}
	}
	if version() >= 6 {
		ways["a signal"] = func(locked bool) bool {
			pid, ended := sleeper()
			run(locked, "/bin/sh", "-c", `kill -TERM "$1"`, "sh", pid)
			select {
			case <-ended:
				return true
			case <-time.After(3 * time.Second):
				return false
			}
		}
		ways["a socket without a file"] = func(locked bool) bool {
			name := "@cullsnap-locktest-" + strconv.Itoa(os.Getpid())
			if locked {
				name += "-locked"
			}
			var listening net.ListenConfig
			listener, err := listening.Listen(context.Background(), "unix", name)
			require.NoError(t, err)
			t.Cleanup(func() { _ = listener.Close() })
			return strings.Contains(run(locked, self, helper, "connect", name), "connected")
		}
	}

	ways["a socket of a file"] = func(locked bool) bool {
		// Short, because a socket's path is bounded.
		dir, err := os.MkdirTemp("/tmp", "l")
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		var listening net.ListenConfig
		listener, err := listening.Listen(context.Background(), "unix", filepath.Join(dir, "s"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })
		return strings.Contains(run(locked, self, helper, "connect", filepath.Join(dir, "s")), "connected")
	}
	ways["a pair of datagram sockets"] = func(locked bool) bool {
		return strings.HasPrefix(run(locked, self, helper, "datagrams"), "made")
	}
	// Some systems give nobody an io_uring: then there is nothing to close.
	if setupRing() == nil {
		ways["an io_uring"] = func(locked bool) bool {
			return strings.HasPrefix(run(locked, self, helper, "uring"), "made")
		}
	}
	ways["the shared memory of another program"] = func(locked bool) bool {
		file, err := os.CreateTemp("/dev/shm", "cullsnap-locktest-")
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(file.Name()) })
		_, err = file.WriteString("SECRETMEMORY")
		require.NoError(t, err)
		require.NoError(t, file.Close())
		return strings.Contains(run(locked, "/bin/cat", file.Name()), "SECRETMEMORY")
	}
	ways["a file that was open by accident"] = func(locked bool) bool {
		photo := filepath.Join(t.TempDir(), "photo")
		require.NoError(t, os.WriteFile(photo, []byte("SECRETOPEN"), 0o600))
		// Without O_CLOEXEC, as a library of the window may open a file.
		number, err := unix.Open(photo, unix.O_RDONLY, 0)
		require.NoError(t, err)
		t.Cleanup(func() { _ = unix.Close(number) })
		return strings.Contains(run(locked, self, helper, "descriptor", strconv.Itoa(number)), "SECRETOPEN")
	}

	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			require.True(t, way(false), "it fails without the lock too")
			assert.False(t, way(true), "the lock leaves it open")
		})
	}
}
