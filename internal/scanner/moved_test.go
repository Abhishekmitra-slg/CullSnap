package scanner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Photos that were moved aside are not listed again, but a folder that the user
// named "rejected" holds their own photos.
func TestScanLeavesOutMovedPhotos(t *testing.T) {
	root := t.TempDir()
	for i, folder := range []string{"", "duplicates", "CullSnap Rejects", "day/cullsnap rejects", "rejected", "day/Rejected"} {
		path := filepath.Join(root, filepath.FromSlash(folder), string(rune('a'+i))+".jpg")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("photo"), 0o644))
	}
	names := func(dir string) (names []string) {
		photos, err := ScanDirectory(dir)
		require.NoError(t, err)
		for _, p := range photos {
			names = append(names, filepath.Base(p.Path))
		}
		return names
	}
	assert.ElementsMatch(t, []string{"a.jpg", "e.jpg", "f.jpg"}, names(root))
	assert.Equal(t, []string{"c.jpg"}, names(filepath.Join(root, "CullSnap Rejects")), "the folder can be opened")
}
