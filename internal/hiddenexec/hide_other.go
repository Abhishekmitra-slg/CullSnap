//go:build !windows

package hiddenexec

import "os/exec"

// hideConsole does nothing: only Windows opens a console for child processes.
func hideConsole(*exec.Cmd) {}

// suspend does nothing: only Windows needs a program to wait for its job object.
func suspend(*exec.Cmd) {}
