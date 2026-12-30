//go:build windows

package hiddenexec

import (
	"os/exec"
	"syscall"
)

// createNoWindow is the Win32 CREATE_NO_WINDOW process creation flag, which the
// syscall package does not export.
const createNoWindow = 0x08000000

// hideConsole uses CREATE_NO_WINDOW rather than SysProcAttr.HideWindow because
// it stops the window being created at all, instead of creating it hidden, and
// console programs started by the child inherit the same windowless console.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}
