package logger

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestRotatingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	require.NoError(t, os.WriteFile(path, []byte("one\n"), 0o600))
	r, err := openRotating(path, 8, 2)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, r.Close()) })

	// "two" still fits beside what an earlier run wrote.
	for _, record := range []string{"two\n", "three\n", "four\n", "five\n"} {
		_, err := r.Write([]byte(record))
		require.NoError(t, err)
	}

	assert.Equal(t, "five\n", readLog(t, path))
	assert.Equal(t, "four\n", readLog(t, path+".1"))
	assert.Equal(t, "three\n", readLog(t, path+".2"))
	assert.NoFileExists(t, path+".3")
}

func TestRotatingFile_KeepsLoggingWhenItCannotRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	// A folder that is not empty cannot be replaced by a file.
	require.NoError(t, os.MkdirAll(filepath.Join(path+".1", "in-the-way"), 0o700))
	r, err := openRotating(path, 8, 1)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, r.Close()) })

	for _, record := range []string{"first\n", "second\n"} {
		_, err := r.Write([]byte(record))
		require.NoError(t, err)
	}

	assert.Contains(t, readLog(t, path), "first\n")
	assert.Contains(t, readLog(t, path), "Failed to start a new log file")
	assert.Contains(t, readLog(t, path), "second\n")
}
