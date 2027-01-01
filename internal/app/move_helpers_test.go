package app

import (
	"cullsnap/internal/moves"
	"cullsnap/internal/storage"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// newDuplicatesFolder creates three identical throwaway photos.
func newDuplicatesFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 90, 255})
		}
	}
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		f, err := os.Create(filepath.Join(dir, name))
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, img, nil))
		require.NoError(t, f.Close())
	}
	return dir
}

func proposedPaths(res *moves.DedupeResult) []string {
	var paths []string
	for g := range res.DuplicateGroups {
		duplicates := res.DuplicateGroups[g].Duplicates
		for i := range duplicates {
			for j := range duplicates[i].Files {
				paths = append(paths, duplicates[i].Files[j].Path)
			}
			paths = append(paths, duplicates[i].Sidecars...)
		}
	}
	return paths
}

func newDuplicatesApp(t *testing.T) (a *App, store *storage.SQLiteStore) {
	t.Helper()
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return NewApp(store), store
}
