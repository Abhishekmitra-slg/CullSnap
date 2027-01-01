//go:build windows

package device

import (
	"bytes"
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"time"
)

// powershellExe is the canonical path to Windows PowerShell v1.0.
// We use the full path to avoid PATH hijacking.
const powershellExe = `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`

// powershellExePath verifies that the PowerShell binary exists and is a regular
// file. This is a pre-flight diagnostic check for better error messages — not
// an atomic security gate (the binary could theoretically be removed between
// this check and exec). Returns the verified path or an error.
func powershellExePath() (string, error) {
	info, err := os.Stat(powershellExe)
	if err != nil {
		return "", fmt.Errorf("powershell: binary not found at %s: %w", powershellExe, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("powershell: path is a directory, not an executable: %s", powershellExe)
	}
	return powershellExe, nil
}

// runPowerShell runs a script without stdin and returns its stdout. Stderr is
// logged on error.
func runPowerShell(ctx context.Context, script string) ([]byte, error) {
	if _, err := powershellExePath(); err != nil {
		return nil, err
	}

	encoded := encodePowerShellScript(script)
	logger.Log.Debug("runPowerShell: launching",
		"exe", powershellExe,
		"encodedLen", len(encoded),
	)

	stdout, stderr, err := execPowerShell(ctx, encoded, nil)
	if err != nil {
		logger.Log.Error("runPowerShell: execution failed",
			"err", err,
			"stderr", string(stderr),
		)
		if len(stderr) > 0 {
			return nil, fmt.Errorf("powershell: %w; stderr: %s", err, bytes.TrimSpace(stderr))
		}
		return nil, fmt.Errorf("powershell: %w", err)
	}

	if len(stderr) > 0 {
		logger.Log.Debug("runPowerShell: script produced stderr output",
			"stderr", string(stderr),
		)
	}

	return stdout, nil
}

// runPowerShellWithStdin runs a script with stdinData on its stdin, so that
// parameters never appear on the command line. It returns stdout and stderr.
func runPowerShellWithStdin(ctx context.Context, script string, stdinData []byte) (stdout, stderr []byte, err error) {
	if _, err2 := powershellExePath(); err2 != nil {
		return nil, nil, err2
	}

	encoded := encodePowerShellScript(script)
	logger.Log.Debug("runPowerShellWithStdin: launching",
		"exe", powershellExe,
		"encodedLen", len(encoded),
		"stdinLen", len(stdinData),
	)

	stdout, stderr, err = execPowerShell(ctx, encoded, stdinData)
	if err != nil {
		logger.Log.Error("runPowerShellWithStdin: execution failed",
			"err", err,
			"stderr", string(bytes.TrimSpace(stderr)),
		)
		return stdout, stderr, fmt.Errorf("powershell: %w", err)
	}

	if len(stderr) > 0 {
		logger.Log.Debug("runPowerShellWithStdin: script produced stderr output",
			"stderr", string(stderr),
		)
	}

	return stdout, stderr, nil
}

// execPowerShell builds the command line and runs it.
//
// The executable is always the constant powershellExe, never derived from input,
// so there is no PATH hijacking. encodedScript is base64 only and each argument
// is a separate argv entry, so no shell parses it.
func execPowerShell(ctx context.Context, encodedScript string, stdinData []byte) (stdout, stderr []byte, err error) {
	args := []string{
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodedScript, // base64 only
	}

	// #nosec G204 -- exe is the package-level constant powershellExe; args
	// contain only static flags plus a base64-encoded script (no shell metacharacters).
	cmd := hiddenexec.CommandContext(ctx, powershellExe, args...)
	// After a cancel, do not wait for a process that inherited the output.
	cmd.WaitDelay = 5 * time.Second

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if len(stdinData) > 0 {
		cmd.Stdin = bytes.NewReader(stdinData)
	}

	if err = cmd.Run(); err != nil {
		return stdoutBuf.Bytes(), stderrBuf.Bytes(), err
	}

	return stdoutBuf.Bytes(), stderrBuf.Bytes(), nil
}
