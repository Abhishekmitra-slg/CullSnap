package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func layoutTestApp(t *testing.T) *App {
	t.Helper()
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return NewApp(store)
}

func TestSaveLayout(t *testing.T) {
	a := layoutTestApp(t)
	saved, err := a.GetLayout()
	require.NoError(t, err)
	assert.Empty(t, saved)

	require.NoError(t, a.SaveLayout(`{"sidebar":240}`))

	for name, layout := range map[string]string{
		"empty":         "",
		"not JSON":      "{sidebar",
		"not an object": "[1,2]",
		"too large":     `{"a":"` + strings.Repeat("x", maxLayoutBytes) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			require.Error(t, a.SaveLayout(layout))
		})
	}
	saved, err = a.GetLayout()
	require.NoError(t, err)
	assert.Equal(t, `{"sidebar":240}`, saved, "a refused layout must not replace the saved one")
}

func TestRecentFolders(t *testing.T) {
	a := layoutTestApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.jpg")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	gone := filepath.Join(dir, "gone")

	assert.True(t, a.FolderExists(dir))
	assert.False(t, a.FolderExists(file))
	assert.False(t, a.FolderExists(gone))

	require.NoError(t, a.store.AddRecent(dir))
	require.NoError(t, a.store.AddRecent(gone))
	require.NoError(t, a.RemoveRecentFolder(gone))
	recents, err := a.GetRecentFolders()
	require.NoError(t, err)
	assert.Equal(t, []string{dir}, recents)
}
