package lock

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These run the system's own sandbox, so only a Mac can run them.
func TestTheSystemHoldsTheLock(t *testing.T) {
	require.True(t, Available())
	outside, inside, work := t.TempDir(), t.TempDir(), t.TempDir()
	photo := filepath.Join(outside, "Zoë's (photo).txt")
	own := filepath.Join(inside, "program.txt")
	require.NoError(t, os.WriteFile(photo, []byte("the photo"), 0o600))
	require.NoError(t, os.WriteFile(own, []byte("its own"), 0o600))
	rules := Rules{Read: []string{inside}, Write: []string{work}}

	run := func(program string, args ...string) (string, error) {
		path, wrapped, err := Command(rules, program, args)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := hiddenexec.CommandContext(ctx, path, wrapped...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run("/bin/cat", own)
	require.NoError(t, err, out)
	assert.Equal(t, "its own", out)

	out, err = run("/bin/cat", photo)
	require.Error(t, err)
	assert.NotContains(t, out, "the photo")

	_, err = run("/bin/sh", "-c", `echo x > "$1"`, "sh", filepath.Join(outside, "new.txt"))
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(outside, "new.txt"))

	out, err = run("/bin/sh", "-c", "echo x > made.txt")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(work, "made.txt"))

	// Neither another program nor launchd does it for the locked one.
	marker := filepath.Join(outside, "escaped")
	script := filepath.Join(work, "escape.command")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ntouch \""+marker+"\"\n"), 0o700)) //nolint:gosec // A script of the test's own, which has to run.
	_, _ = run("/usr/bin/open", script)
	_, _ = run("/bin/launchctl", "submit", "-l", "cullsnap.locktest", "--", "/usr/bin/touch", marker)
	time.Sleep(5 * time.Second)
	_, _ = run("/bin/launchctl", "remove", "cullsnap.locktest")
	assert.NoFileExists(t, marker)
}
