package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhotoInfos(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	root := t.TempDir()
	dir := filepath.Join(root, "Shoot_1")
	in := PhotoInfo{Path: filepath.Join(dir, "a.jpg"), FileSize: 10, FileModified: 20, TakenAt: "2026-05-01T14:03:09", Width: 60, Height: 40, Orientation: 6}
	below := PhotoInfo{Path: filepath.Join(dir, "raw", "b.cr3"), FileSize: 1}
	others := []PhotoInfo{
		{Path: filepath.Join(root, "Shoot_10", "a.jpg")},
		{Path: filepath.Join(root, "ShootX1", "a.jpg")}, // _ is not a wildcard
	}
	require.NoError(t, store.SavePhotoInfos(append([]PhotoInfo{in, below}, others...)))

	got, err := store.PhotoInfosBelow(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]PhotoInfo{in.Path: in, below.Path: below}, got)

	in.FileModified, in.TakenAt = 30, ""
	require.NoError(t, store.SavePhotoInfos([]PhotoInfo{in}))
	got, err = store.PhotoInfosBelow(dir)
	require.NoError(t, err)
	assert.Equal(t, in, got[in.Path])
	require.NoError(t, store.SavePhotoInfos(nil))

	// The root folder already ends in a separator.
	top := filepath.VolumeName(dir) + string(filepath.Separator)
	got, err = store.PhotoInfosBelow(top)
	require.NoError(t, err)
	assert.Contains(t, got, in.Path)
}
