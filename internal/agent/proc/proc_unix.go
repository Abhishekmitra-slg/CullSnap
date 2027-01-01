//go:build !windows

package proc

import (
	"cullsnap/internal/logger"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
)

// tree is the program and what it started: its process group, and the children
// that left the group.
type tree struct{ pid int }

func command(path string, args []string) (*exec.Cmd, error) {
	return newCommand(path, args), nil
}

func startTree(cmd *exec.Cmd) (tree, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return tree{}, err
	}
	return tree{pid: cmd.Process.Pid}, nil
}

// children returns everything the program started that can be found now.
func (t tree) children() []processID { return descendants(t.pid) }

// kill ends the process group.
func (t tree) kill() { signalGroup(t.pid, syscall.SIGKILL) }

// end ends the group, and the children listed earlier or now that left it. Once
// the program has been waited for, its number may belong to another program, so
// only the children listed earlier, which are checked one by one, are touched.
func (t tree) end(earlier []processID, exited bool) {
	if exited {
		endProcesses(earlier)
		return
	}
	// Stopped first, so that nothing starts another program while being listed.
	signalGroup(t.pid, syscall.SIGSTOP)
	now := descendants(t.pid)
	t.kill()
	endProcesses(append(now, earlier...))
}

func (t tree) release() {}

func signalGroup(pid int, signal syscall.Signal) {
	// A negative number names the group. "No such process" means all have ended.
	err := syscall.Kill(-pid, signal)
	if err != nil && !errors.Is(err, syscall.ESRCH) && !errors.Is(err, os.ErrProcessDone) {
		// macOS answers "not permitted" for a group of which only ended processes are left.
		logger.Log.Debug("agent: failed to signal the program's group", slog.Int("pid", pid), slog.Any("error", err))
	}
}
