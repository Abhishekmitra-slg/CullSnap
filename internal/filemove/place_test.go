package filemove

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaceLeavesNothingBehindWhenOneFileFails(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	first, second := filepath.Join(src, "0.jpg"), filepath.Join(src, "1.xmp")
	require.NoError(t, os.WriteFile(first, []byte("one"), 0o600))
	require.NoError(t, os.Mkdir(second, 0o700)) // not a file, so it cannot be placed

	_, err := Place([]Move{
		{OriginalPath: first, MovedPath: filepath.Join(dst, "a.jpg")},
		{OriginalPath: second, MovedPath: filepath.Join(dst, "a.xmp")},
	})

	require.Error(t, err)
	entries, err := os.ReadDir(dst)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.FileExists(t, first)
}

func TestPlaceRefusesOneNameForTwoFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	first, second := filepath.Join(src, "0"), filepath.Join(src, "1")
	require.NoError(t, os.WriteFile(first, []byte("one"), 0o600))
	require.NoError(t, os.WriteFile(second, []byte("two"), 0o600))
	name := filepath.Join(dst, "a.xmp")

	_, err := Place([]Move{{OriginalPath: first, MovedPath: name}, {OriginalPath: second, MovedPath: name}})

	// A drive that ignores case sees "a.xmp" and "a.XMP" like this.
	require.ErrorContains(t, err, "two files of one shot")
	entries, err := os.ReadDir(dst)
	require.NoError(t, err)
	assert.Empty(t, entries)
}
