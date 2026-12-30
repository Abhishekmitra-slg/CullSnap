//go:build !windows

package hiddenexec

import "os/exec"

// hideConsole does nothing: only Windows opens a console for child processes.
func hideConsole(*exec.Cmd) {}
