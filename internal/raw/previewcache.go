package raw

import (
	"bytes"
	"crypto/md5"
	"cullsnap/internal/logger"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"time"
)

var previewCacheDir string

// PreviewVersion changes when ExtractPreview starts to return something else for
// the same file, so that previews and thumbnails cached earlier are made again.
const PreviewVersion = "4"

// InitPreviewCache creates dir and uses it as the preview cache directory.
func InitPreviewCache(dir string) error {
	previewCacheDir = dir
	return os.MkdirAll(previewCacheDir, 0o755)
}

// GetCachedPreview returns a previously cached preview JPEG for the given RAW file path.
// Older versions cached CR2 sensor data here, so an entry that does not decode is an error.
func GetCachedPreview(path string) ([]byte, error) {
	cachePath := previewCachePath(path)
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, err
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("cached preview does not decode: %w", err)
	}
	noteUse(cachePath)
	logger.Log.Debug("raw: preview cache hit", "path", path)
	return data, nil
}

// noteUse sets the time of a cached preview to now, at most once a day. The time
// says which previews were unused the longest, when the cache is over its limit.
func noteUse(cachePath string) {
	info, err := os.Stat(cachePath)
	if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
		return
	}
	now := time.Now()
	if err := os.Chtimes(cachePath, now, now); err != nil {
		logger.Log.Debug("raw: failed to note the use of a preview", "error", err)
	}
}

// CachePreview writes a preview JPEG to the disk cache atomically (temp + rename).
func CachePreview(path string, data []byte) error {
	cachePath := previewCachePath(path)
	tmpPath := cachePath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, cachePath)
}

func previewCachePath(path string) string {
	info, err := os.Stat(path)
	var modTime string
	if err == nil {
		modTime = info.ModTime().String()
	}
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-md5
	hash := md5.Sum([]byte(PreviewVersion + path + modTime)) //nolint:gosec // MD5 used for cache key, not security
	return filepath.Join(previewCacheDir, fmt.Sprintf("%x.jpg", hash))
}
