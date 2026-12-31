package image

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sparseFile makes a file of the given size that takes no space on the disk.
func sparseFile(t *testing.T, path string, size int64, age time.Duration) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	require.NoError(t, os.Truncate(path, size))
	used := time.Now().Add(-age)
	require.NoError(t, os.Chtimes(path, used, used))
}

func TestTrimThumbnails(t *testing.T) {
	dir := t.TempDir()
	short, long := strings.Repeat("a", 32), strings.Repeat("b", 64)
	old := filepath.Join(dir, short+".jpg")
	recent := filepath.Join(dir, long+".jpg")
	// Neither may be touched, however old: a photo, and one an earlier version imported.
	photo := filepath.Join(dir, "IMG_0001.jpg")
	imported := filepath.Join(dir, "imports", short+".jpg")
	oldHEIC := filepath.Join(dir, "heic", strings.Repeat("c", 64)+".jpg")
	sparseFile(t, old, thumbLimit, 48*time.Hour)
	sparseFile(t, recent, 1024, time.Hour)
	sparseFile(t, photo, thumbLimit, 100*time.Hour)
	sparseFile(t, imported, thumbLimit, 100*time.Hour)
	sparseFile(t, oldHEIC, heicLimit+1, 48*time.Hour)

	require.NoError(t, TrimThumbnails(t.Context(), dir))

	assert.NoFileExists(t, old)
	assert.NoFileExists(t, oldHEIC)
	assert.FileExists(t, recent)
	assert.FileExists(t, photo)
	assert.FileExists(t, imported)
}

func TestTrimPreviews(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, strings.Repeat("a", 32)+".jpg")
	recent := filepath.Join(dir, strings.Repeat("b", 32)+".jpg")
	leftover := filepath.Join(dir, strings.Repeat("c", 32)+".jpg.tmp")
	sparseFile(t, old, previewLimit, 48*time.Hour)
	sparseFile(t, recent, 1024, time.Hour)
	sparseFile(t, leftover, 1, 48*time.Hour)

	require.NoError(t, TrimPreviews(t.Context(), dir))

	assert.NoFileExists(t, old)
	assert.NoFileExists(t, leftover)
	assert.FileExists(t, recent)
}

func TestThumbCacheHitCountsAsUse(t *testing.T) {
	tc, err := NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	taken := time.Now()
	thumb := filepath.Join(tc.CacheDir(), ThumbName("/photos/a.jpg", taken))
	sparseFile(t, thumb, 10, 72*time.Hour)

	assert.Equal(t, thumb, tc.GetCachedPath("/photos/a.jpg", taken))

	info, err := os.Stat(thumb)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), info.ModTime(), time.Minute)
}
