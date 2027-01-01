package agent

import "os/exec"

// ownSession does nothing: there is no login shell to ask on Windows.
func ownSession(*exec.Cmd) {}
