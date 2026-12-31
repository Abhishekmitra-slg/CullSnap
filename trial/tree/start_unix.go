//go:build !windows

package tree

import (
	"os/exec"
	"syscall"
)

func Start(cmd *exec.Cmd) (*Proc, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Proc{Cmd: cmd, stop: func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }}, nil
}
