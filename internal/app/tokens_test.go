package app

import (
	"cullsnap/internal/paths"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenDir(t *testing.T) {
	writeKey := func(t *testing.T, dir string) string {
		t.Helper()
		require.NoError(t, os.MkdirAll(dir, 0o700))
		key := filepath.Join(dir, ".key")
		require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
		return key
	}
	layout := func(root string) paths.Layout {
		return paths.Layout{Config: filepath.Join(root, "config"), Cache: filepath.Join(root, "cache")}
	}

	t.Run("without folders from main", func(t *testing.T) {
		old := filepath.Join(t.TempDir(), "cloud")
		key := writeKey(t, old)
		assert.Equal(t, old, (&App{}).tokenDir(old))
		assert.FileExists(t, key)
	})

	t.Run("moves", func(t *testing.T) {
		t.Setenv(paths.DataDirEnv, "")
		a := &App{Paths: layout(t.TempDir())}
		old := filepath.Join(a.Paths.Thumbs(), "cloud")
		key := writeKey(t, old)
		assert.Equal(t, a.Paths.Tokens(), a.tokenDir(old))
		assert.NoFileExists(t, key)
		assert.FileExists(t, filepath.Join(a.Paths.Tokens(), ".key"))
	})

	t.Run("redirected app leaves real folders alone", func(t *testing.T) {
		data := t.TempDir()
		t.Setenv(paths.DataDirEnv, data)
		a := &App{Paths: layout(data)}
		old := filepath.Join(t.TempDir(), "cloud")
		key := writeKey(t, old)
		assert.Equal(t, a.Paths.Tokens(), a.tokenDir(old))
		assert.FileExists(t, key)
		assert.NoFileExists(t, filepath.Join(a.Paths.Tokens(), ".key"))
	})
}

// Two windows that start together must leave the tokens in the new folder.
func TestTokenDirTwoWindows(t *testing.T) {
	t.Setenv(paths.DataDirEnv, "")
	for range 100 {
		root := t.TempDir()
		a := &App{Paths: paths.Layout{Config: filepath.Join(root, "config"), Cache: filepath.Join(root, "cache")}}
		old := filepath.Join(a.Paths.Thumbs(), "cloud")
		require.NoError(t, os.MkdirAll(old, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(old, ".key"), make([]byte, 32), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(old, "google_drive.enc"), []byte("x"), 0o600))

		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() { assert.Equal(t, a.Paths.Tokens(), a.tokenDir(old)) })
		}
		wg.Wait()

		require.FileExists(t, filepath.Join(a.Paths.Tokens(), "google_drive.enc"))
		require.FileExists(t, filepath.Join(a.Paths.Tokens(), ".key"))
	}
}
