package proc

import (
	"bufio"
	"cullsnap/internal/logger"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v3/process"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// role lets the test binary play the program being run and its children.
const role = "PROC_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(role) {
	case "":
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "polite": // ends when its input does
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case "terminal":
		tryTerminal()
		os.Exit(0)
	case "tree", "tree-and-exit":
		os.Exit(playTree(os.Getenv(role) == "tree-and-exit"))
	}
	dir, err := os.MkdirTemp("", "proc")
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

// playTree starts two children, one of which leaves the process group, prints
// their numbers and waits to be ended, or for a line when it is to end alone.
func playTree(exit bool) int {
	var pids []string
	for _, detached := range []bool{false, true} {
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), role+"=sleep")
		if detached {
			detach(child)
		}
		if err := child.Start(); err != nil {
			return 1
		}
		pids = append(pids, strconv.Itoa(child.Process.Pid))
	}
	fmt.Println(strings.Join(pids, " "))
	if exit {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return 3
	}
	time.Sleep(time.Minute)
	return 0
}

func spec(t *testing.T, as string) Spec {
	t.Helper()
	self, err := os.Executable()
	require.NoError(t, err)
	return Spec{
		Path:       self,
		Dir:        t.TempDir(),
		Env:        Environment(os.Environ(), nil, map[string]string{role: as}),
		RuntimeDir: t.TempDir(),
	}
}

func startProcess(t *testing.T, s Spec) *Process {
	t.Helper()
	p, err := Start(s)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, p.Stop(0)) })
	return p
}

func children(t *testing.T, p *Process) []int {
	t.Helper()
	line, err := bufio.NewReader(p.Stdout).ReadString('\n')
	require.NoError(t, err)
	var pids []int
	for _, field := range strings.Fields(line) {
		pid, err := strconv.Atoi(field)
		require.NoError(t, err)
		pids = append(pids, pid)
	}
	require.Len(t, pids, 2)
	return pids
}

// runs reports whether the process still does anything. An ended process that
// nobody has collected yet does not count.
func runs(pid int) bool {
	p, err := process.NewProcess(int32(pid))
	if err != nil {
		return false
	}
	status, err := p.Status()
	if err != nil {
		running, err := p.IsRunning()
		return err == nil && running
	}
	return len(status) == 0 || status[0] != process.Zombie
}

func assertEnded(t *testing.T, pids ...int) {
	t.Helper()
	for _, pid := range pids {
		ended := assert.Eventually(t, func() bool { return !runs(pid) }, 10*time.Second, 20*time.Millisecond,
			"process %d still runs", pid)
		if !ended {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	}
}

func records(t *testing.T, runtimeDir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(runtimeDir, recordDir, recordPrefix+"*"))
	require.NoError(t, err)
	return files
}

func TestStopEndsEverything(t *testing.T) {
	s := spec(t, "tree")
	p := startProcess(t, s)
	pids := children(t, p)
	assert.Len(t, records(t, s.RuntimeDir), 1)

	require.NoError(t, p.Stop(100*time.Millisecond))

	assertEnded(t, append(pids, p.PID())...)
	assert.Empty(t, records(t, s.RuntimeDir))
	select {
	case <-p.Done():
	default:
		t.Fatal("not done after Stop")
	}
	assert.Error(t, p.Err(), "it was killed")
	assert.NoError(t, p.Stop(0), "stopping twice is harmless")
}

func TestStopLetsAProgramEndByItself(t *testing.T) {
	p := startProcess(t, spec(t, "polite"))
	begin := time.Now()
	require.NoError(t, p.Stop(30*time.Second))
	assert.Less(t, time.Since(begin), 20*time.Second)
	assert.NoError(t, p.Err())
}

func TestAProgramThatEndsTakesItsGroupAlong(t *testing.T) {
	p := startProcess(t, spec(t, "tree-and-exit"))
	pids := children(t, p)
	_, err := io.WriteString(p.Stdin, "go\n")
	require.NoError(t, err)
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not end")
	}
	var exit *exec.ExitError
	require.ErrorAs(t, p.Err(), &exit)
	assert.Equal(t, 3, exit.ExitCode())

	assertEnded(t, pids[0])
	// The job also holds the child that left the group. Elsewhere it can't be
	// found once its parent is gone, so end it here.
	if runtime.GOOS == "windows" {
		assertEnded(t, pids[1])
	} else if child, err := os.FindProcess(pids[1]); err == nil {
		_ = child.Kill()
	}
}

func TestStartRefuses(t *testing.T) {
	good := spec(t, "polite")
	tests := []struct {
		name   string
		change func(*Spec)
		want   string
	}{
		{"relative program", func(s *Spec) { s.Path = "node" }, "not absolute"},
		{"relative folder", func(s *Spec) { s.Dir = "." }, "not absolute"},
		{"missing program", func(s *Spec) { s.Path = filepath.Join(s.Dir, "missing.exe") }, "failed to start"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := good
			tt.change(&s)
			_, err := Start(s)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestStopLeftovers(t *testing.T) {
	require.NoError(t, StopLeftovers(t.TempDir()))

	s := spec(t, "tree")
	p := startProcess(t, s)
	pids := children(t, p)
	files := records(t, s.RuntimeDir)
	require.Len(t, files, 1)

	// Its owner, this test, still runs.
	require.NoError(t, StopLeftovers(s.RuntimeDir))
	assert.True(t, runs(p.PID()))

	// An owner that is gone, as after a crash.
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	var note programRecord
	require.NoError(t, json.Unmarshal(data, &note))
	note.Owner.StartedAt -= time.Hour.Milliseconds()

	// A number that another program has since got must be left alone.
	stale := note
	stale.Program.StartedAt -= time.Hour.Milliseconds()
	write := func(name string, record programRecord) {
		data, err := json.Marshal(record)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(s.RuntimeDir, recordDir, name), data, 0o600))
	}
	require.NoError(t, os.Remove(files[0]))
	write(recordPrefix+"stale"+recordSuffix, stale)
	require.NoError(t, StopLeftovers(s.RuntimeDir))
	assert.True(t, runs(p.PID()))
	assert.Empty(t, records(t, s.RuntimeDir))

	write(recordPrefix+"left"+recordSuffix, note)
	require.NoError(t, os.WriteFile(filepath.Join(s.RuntimeDir, recordDir, recordPrefix+"cut"+recordSuffix), []byte("{"), 0o600))
	require.NoError(t, StopLeftovers(s.RuntimeDir))
	assertEnded(t, append(pids, p.PID())...)
	assert.Empty(t, records(t, s.RuntimeDir))
}

func TestEnvironment(t *testing.T) {
	parent := []string{
		"HOME=/h", "PATH=/bin", "DISPLAY=:0", "WAYLAND_DISPLAY=w", "XAUTHORITY=/a", "DBUS_SESSION_BUS_ADDRESS=unix:b", "Path=C:", "LC_ALL=C", "XDG_CONFIG_HOME=/x", "https_proxy=p",
		"SystemRoot=C:\\W", "temp=t", "KEY=k", "OTHER=o", "NODE_OPTIONS=--require=x", "NODE_PATH=/n",
		"CULLSNAP_DATA_DIR=/d", "CULLSNAP_BRIDGE_SECRET=s", "GOOGLE_DRIVE_CLIENT_SECRET=s", "=C:=C:\\", "broken",
	}
	tests := []struct {
		name, goos string
		pass       []string
		set        map[string]string
		want       []string
	}{
		{
			name: "unix", goos: "linux",
			want: []string{
				"DBUS_SESSION_BUS_ADDRESS=unix:b", "DISPLAY=:0", "HOME=/h", "LC_ALL=C", "PATH=/bin",
				"WAYLAND_DISPLAY=w", "XAUTHORITY=/a", "XDG_CONFIG_HOME=/x", "https_proxy=p",
			},
		},
		{
			name: "windows ignores case", goos: "windows",
			want: []string{"Path=C:", "SystemRoot=C:\\W", "https_proxy=p", "temp=t"},
		},
		{
			name: "passed through and set", goos: "linux",
			pass: []string{"KEY", "CULLSNAP_DATA_DIR", "GOOGLE_DRIVE_CLIENT_SECRET", "NODE_OPTIONS"},
			set:  map[string]string{"HOME": "/other", "DISABLE_AUTOUPDATER": "1", "CULLSNAP_X": "y", "NODE_PATH": "/n"},
			want: []string{
				"DBUS_SESSION_BUS_ADDRESS=unix:b", "DISABLE_AUTOUPDATER=1", "DISPLAY=:0", "HOME=/other", "KEY=k", "LC_ALL=C",
				"PATH=/bin", "WAYLAND_DISPLAY=w", "XAUTHORITY=/a", "XDG_CONFIG_HOME=/x", "https_proxy=p",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, environment(tt.goos, parent, tt.pass, tt.set))
		})
	}
}

func TestAnEmptyEnvironmentStaysEmpty(t *testing.T) {
	s := spec(t, "polite")
	s.Env = nil
	p := startProcess(t, s)
	assert.NotNil(t, p.cmd.Env, "a nil environment would hand over CullSnap's own")
	assert.Empty(t, p.cmd.Env)
}

func TestBatchCommandLine(t *testing.T) {
	line, err := batchCommandLine(`C:\Users\Zoë Müller\npm\agent.cmd`, []string{"--acp", `C:\x y\`, "", "a=b,c@d+e"})
	require.NoError(t, err)
	assert.Equal(t, `cmd.exe /d /v:off /s /c ""C:\Users\Zoë Müller\npm\agent.cmd" "--acp" "C:\x y\\" "" "a=b,c@d+e""`, line)

	for _, bad := range []string{`a&b`, `a|b`, `a>b`, `a<b`, `a^b`, `a%PATH%`, `a!b`, `a"b`, "a\nb", `a;b`} {
		_, err := batchCommandLine(`C:\agent.cmd`, []string{bad})
		assert.ErrorContains(t, err, "can't safely pass", "argument %q", bad)
		_, err = batchCommandLine(`C:\`+bad+`\agent.cmd`, nil)
		assert.ErrorContains(t, err, "its path holds", "path %q", bad)
	}
	// Harmless in the quoted path, but not accepted as an argument.
	for _, odd := range []string{`Program Files (x86)`, `O'Brien`, `RUNNER~1`} {
		_, err := batchCommandLine(`C:\`+odd+`\agent.cmd`, nil)
		require.NoError(t, err, "path %q", odd)
		_, err = batchCommandLine(`C:\agent.cmd`, []string{odd})
		assert.ErrorContains(t, err, "can't safely pass", "argument %q", odd)
	}
}

// A program that does not read its input leaves a Write to it waiting, which
// closing that input must not wait for.
func TestStopWhileAWriteIsBlocked(t *testing.T) {
	p := startProcess(t, spec(t, "sleep"))
	written := make(chan error, 1)
	go func() {
		_, err := p.Stdin.Write(make([]byte, 8<<20))
		written <- err
	}()
	// Long enough for the write to fill the pipe and wait.
	time.Sleep(200 * time.Millisecond)

	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(100 * time.Millisecond) }()
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("Stop waits for the blocked write")
	}
	select {
	case err := <-written:
		assert.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the write is still blocked")
	}
}
