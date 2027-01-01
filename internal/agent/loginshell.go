package agent

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// shellTimeout bounds the question to the person's login shell.
const shellTimeout = 5 * time.Second

// marker stands around the answer, because a shell's start files may print.
const marker = "\x1e"

// LoginShellVariable asks the person's login shell for a variable. On Windows
// there is none to ask: programs already have the person's variables.
func LoginShellVariable(ctx context.Context, name string) (string, error) {
	if runtime.GOOS == "windows" {
		return "", nil
	}
	if !variableName.MatchString(name) {
		return "", fmt.Errorf("%q is not the name of a variable", name)
	}
	shell := os.Getenv("SHELL")
	if !filepath.IsAbs(shell) {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(ctx, shellTimeout)
	defer cancel()
	// The name was checked, so it can stand in the command.
	script := `printf '\036%s\036' "$` + name + `"`
	cmd := hiddenexec.CommandContext(ctx, shell, "-l", "-i", "-c", script)
	ownSession(cmd)
	// A shell that waits for a child which keeps the output open must not keep
	// this waiting.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	parts := strings.Split(string(out), marker)
	if len(parts) >= 3 {
		return parts[len(parts)-2], nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to ask the login shell: %w", err)
	}
	return "", nil
}
