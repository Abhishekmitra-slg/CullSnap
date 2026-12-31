// Package hiddenexec starts command line helpers (PowerShell, FFmpeg,
// llama-server, ...) without flashing a console window on Windows.
//
// CullSnap is a GUI-subsystem program there, so it owns no console and Windows
// opens a new, visible one for every console program it starts. Building
// commands here rather than with os/exec keeps that detail in one place;
// TestNoVisibleConsoleLaunches rejects new direct calls.
//
// Programs that show their own window (explorer, CullSnap itself) do not need it.
package hiddenexec

import (
	"context"
	"os/exec"
)

// CommandContext is exec.CommandContext for console programs. On Windows the
// child gets no console window; on other platforms it behaves identically.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 G702 -- callers pass provisioned or constant paths // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	hideConsole(cmd)
	return cmd
}

// SuspendedCommand is for a console program that must not run before it is placed
// in a Windows job object: there it starts without a window and suspended, and
// the caller resumes it. On other platforms it is a plain command. It takes no
// context, because ending such a program means ending everything it started.
func SuspendedCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...) // #nosec G204 -- callers pass absolute paths of programs the user chose // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	hideConsole(cmd)
	suspend(cmd)
	return cmd
}
