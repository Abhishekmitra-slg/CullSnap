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

// createSuspended is the Win32 CREATE_SUSPENDED process creation flag.
const createSuspended = 0x00000004

// suspend keeps the program from running until its main thread is resumed. It
// adds to the flags that hideConsole set.
func suspend(cmd *exec.Cmd) {
	cmd.SysProcAttr.CreationFlags |= createSuspended
}
