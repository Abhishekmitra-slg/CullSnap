//go:build windows

package proc

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detach starts the child without a console and in a group of its own.
func detach(cmd *exec.Cmd) {
	const detachedProcess = 0x00000008
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}

// A batch file in a folder with spaces gets its arguments as they were given.
func TestBatchFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space ü")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	batch := filepath.Join(dir, "agent.cmd")
	require.NoError(t, os.WriteFile(batch, []byte("@echo off\r\necho [%~1][%~2]\r\n"), 0o755))

	p := startProcess(t, Spec{Path: batch, Args: []string{"one two", "a=b,c"}, Dir: dir, Env: Environment(os.Environ(), nil, nil)})
	out, err := io.ReadAll(p.Stdout)
	require.NoError(t, err)
	assert.Equal(t, "[one two][a=b,c]\r\n", string(out))
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the batch file did not end")
	}
	assert.NoError(t, p.Err())
}

func TestFilesThatAreNoProgramsAreRefused(t *testing.T) {
	for _, name := range []string{`C:\x\agent`, `C:\x\agent.ps1`, `C:\x\agent.vbs`} {
		_, err := Start(Spec{Path: name, Dir: t.TempDir()})
		assert.ErrorContains(t, err, "is not a program", name)
	}
	// Windows reads this name as agent.cmd.
	_, err := Start(Spec{Path: `C:\a&b\agent.cmd. `, Dir: t.TempDir()})
	assert.ErrorContains(t, err, "its path holds")
}
