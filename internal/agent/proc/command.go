package proc

import (
	"cullsnap/internal/hiddenexec"
	"os/exec"
)

// newCommand builds a command whose program starts without a console window and,
// on Windows, suspended, so that it can be put into its job before it runs.
func newCommand(path string, args []string) *exec.Cmd {
	return hiddenexec.SuspendedCommand(path, args...)
}
