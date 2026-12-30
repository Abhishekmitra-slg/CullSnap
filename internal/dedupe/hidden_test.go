package dedupe

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// foundFiles runs FindDuplicates on root and returns every file it took into account.
func foundFiles(t *testing.T, root string) []string {
	t.Helper()
	groups, err := FindDuplicates(context.Background(), root, 8, "", nil)
	require.NoError(t, err)
	var files []string
	for _, g := range groups {
		for _, p := range g.Photos {
			files = append(files, p.Files()...)
		}
	}
	return files
}

func writeImages(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, createTestImage(path, 64, 64, color.RGBA{R: 200, A: 255}))
	}
}

// A hidden copy, such as a deleted photo in the trash of a memory card, must never
// take the place of the photo the user can see.
func TestFindDuplicatesIgnoresHiddenEntries(t *testing.T) {
	root := t.TempDir()
	visible := filepath.Join(root, "DCIM", "IMG_1.png")
	writeImages(t,
		visible,
		filepath.Join(root, ".Trashes", "501", "IMG_1.png"),
		filepath.Join(root, "DCIM", "._IMG_1.png"),
	)

	assert.Equal(t, []string{visible}, foundFiles(t, root))
}

func TestFindDuplicatesOpensHiddenRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".private")
	photo := filepath.Join(root, "IMG_1.png")
	writeImages(t, photo)

	assert.Equal(t, []string{photo}, foundFiles(t, root))
}
