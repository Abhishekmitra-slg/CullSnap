//go:build !windows

package agent

import (
	"os/exec"
	"syscall"
)

// ownSession puts the shell in a session of its own. An interactive shell takes
// the terminal of the session it is in, which would stop CullSnap when it was
// started from one. At the time limit the whole group ends, with what the
// shell's start files started.
func ownSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
