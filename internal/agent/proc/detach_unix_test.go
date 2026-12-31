//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// detach makes the child leave its parent's process group and session.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
