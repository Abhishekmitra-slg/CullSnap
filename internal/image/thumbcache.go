package image

import (
	"context"
	"crypto/md5"
	"cullsnap/internal/heic"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/safely"
	"cullsnap/internal/video"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// extractVideoThumbnail is replaced in tests, which have no FFmpeg.
var extractVideoThumbnail = video.ExtractThumbnail

// ThumbCache manages a disk-based thumbnail cache.
// Thumbnails are stored in a user-private directory with restricted permissions.
type ThumbCache struct {
	cacheDir      string
	useNativeSips bool
	faceMu        sync.Mutex // held while a face picture is created

	// generate replaces GenerateThumbnail in GenerateBatch, for tests.
	generate func(path string, modTime time.Time) (string, error)
}

// NewThumbCache creates a ThumbCache at the given directory with 0700 permissions.
// Pass AppConfig.CacheDir to ensure the cache location matches what the media server uses.
func NewThumbCache(cacheDir string, useNativeSips bool) (*ThumbCache, error) {
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create thumbnail cache: %w", err)
	}
	logger.Log.Info("Thumbnail cache initialized", "cacheDir", cacheDir, "useNativeSips", useNativeSips)
	return &ThumbCache{cacheDir: cacheDir, useNativeSips: useNativeSips}, nil
}

// CacheDir returns the directory where thumbnails are stored.
func (tc *ThumbCache) CacheDir() string {
	return tc.cacheDir
}

// cacheKey generates a unique filename for a given image path and modification time.
// Uses MD5 of path+modTime to ensure cache invalidation when files change.
func (tc *ThumbCache) cacheKey(path string, modTime time.Time) string {
	if raw.IsHEICExt(filepath.Ext(path)) {
		return heic.CacheKey(path, modTime) + ".jpg"
	}
	return ThumbName(path, modTime)
}

// jpegThumbVersion is part of the name of a JPEG's thumbnail. Earlier thumbnails of
// photos taken on their side lie on their side, so they are made again.
const jpegThumbVersion = "_upright"

// ThumbName returns the name under which the thumbnail of a photo or video other
// than HEIC is cached, for those that read the cache folder themselves.
func ThumbName(path string, modTime time.Time) string {
	key := fmt.Sprintf("%s_%d", path, modTime.UnixNano())
	if raw.IsRAWExt(filepath.Ext(path)) {
		key += raw.PreviewVersion // the preview a thumbnail is made from can change
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".jpg" || ext == ".jpeg" {
		key += jpegThumbVersion
	}
	h := md5.Sum([]byte(key))
	return fmt.Sprintf("%x.jpg", h)
}

// GetCachedPath returns the thumbnail path if it exists in cache.
// Returns empty string if no cache hit.
func (tc *ThumbCache) GetCachedPath(path string, modTime time.Time) string {
	thumbPath := filepath.Join(tc.cacheDir, tc.cacheKey(path, modTime))
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath
	}
	return ""
}

// GenerateThumbnail creates a 300px-wide JPEG thumbnail and stores it in the cache.
// Returns the path to the cached thumbnail.
// File is written with 0600 permissions (owner read/write only).
func (tc *ThumbCache) GenerateThumbnail(path string, modTime time.Time) (string, error) {
	thumbPath := filepath.Join(tc.cacheDir, tc.cacheKey(path, modTime))

	// Check if already cached (race-safe)
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath, nil
	}

	ext := strings.ToLower(filepath.Ext(path))
	isVideo := false
	switch ext {
	case ".mp4", ".mov", ".webm", ".mkv", ".avi":
		isVideo = true
	}

	isRAW := raw.IsRAWExt(ext)

	if isRAW {
		logger.Log.Debug("thumbcache: generating RAW thumbnail", "path", path, "format", raw.FormatName(ext))
		previewBytes, err := raw.ExtractPreview(path)
		if err != nil {
			return "", fmt.Errorf("RAW preview extraction failed for %s: %w", filepath.Base(path), err)
		}

		thumb, err := DecodeRAWThumbnail(previewBytes)
		if err != nil {
			return "", fmt.Errorf("failed to decode RAW preview JPEG: %w", err)
		}

		if err := storeThumbnail(thumb, thumbPath); err != nil {
			return "", err
		}

		logger.Log.Debug("thumbcache: RAW thumbnail generated", "path", path)
		return thumbPath, nil
	}

	// HEIC/HEIF: convert to JPEG via sips/ffmpeg, then resize
	if raw.IsHEICExt(ext) {
		logger.Log.Debug("thumbcache: generating HEIC thumbnail", "path", path)
		tempDir, err := os.MkdirTemp(tc.cacheDir, "heic-*")
		if err != nil {
			return "", fmt.Errorf("failed to create temporary folder: %w", err)
		}
		defer func() { _ = os.RemoveAll(tempDir) }()
		tempJPEG := filepath.Join(tempDir, "photo.jpg")

		if err := heic.ConvertToJPEG(path, tempJPEG, tc.useNativeSips); err != nil {
			return "", fmt.Errorf("HEIC conversion failed for %s: %w", filepath.Base(path), err)
		}

		converted, err := os.Open(tempJPEG)
		if err != nil {
			return "", fmt.Errorf("failed to open converted HEIC: %w", err)
		}
		// The converter can leave the rotation to the viewer, as a note in the JPEG.
		thumb, err := decodeSmaller(context.Background(), converted, true, shrinkToThumbnail)
		_ = converted.Close() // read-only
		if err != nil {
			return "", fmt.Errorf("failed to decode converted HEIC: %w", err)
		}

		if err := storeThumbnail(thumb, thumbPath); err != nil {
			return "", err
		}

		logger.Log.Debug("thumbcache: HEIC thumbnail generated", "path", path)
		return thumbPath, nil
	}

	if isVideo {
		if err := storeVideoThumbnail(path, thumbPath); err != nil {
			return "", err
		}
	} else {
		// Generate photo thumbnail using existing GetThumbnail (EXIF extraction → fallback resize)
		thumb, err := GetThumbnail(path)
		if err != nil {
			return "", fmt.Errorf("thumbnail generation failed for %s: %w", filepath.Base(path), err)
		}

		if err := storeThumbnail(thumb, thumbPath); err != nil {
			return "", err
		}
	}

	logger.Log.Debug("Thumbnail generated", "file", filepath.Base(path), "thumb", filepath.Base(thumbPath))
	return thumbPath, nil
}

// storeVideoThumbnail has FFmpeg write a frame of the video under a temporary name and
// then moves it into place. The name is unique, as in storeThumbnail.
func storeVideoThumbnail(path, thumbPath string) error {
	f, err := os.CreateTemp(filepath.Dir(thumbPath), "thumb-*.tmp") // readable only by the user
	if err != nil {
		return fmt.Errorf("failed to create thumbnail file: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already if all went well
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close thumbnail file: %w", err)
	}

	logger.Log.Debug("thumbcache: extracting video thumbnail", "path", path, "temp", f.Name())
	if err := extractVideoThumbnail(path, f.Name()); err != nil {
		return fmt.Errorf("video thumbnail extraction failed for %s: %w", filepath.Base(path), err)
	}
	// The file exists beforehand, so check that FFmpeg wrote a frame into it.
	info, err := os.Stat(f.Name())
	if err != nil {
		return fmt.Errorf("failed to inspect video thumbnail: %w", err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("video thumbnail extraction produced nothing for %s", filepath.Base(path))
	}
	if err := os.Rename(f.Name(), thumbPath); err != nil {
		return fmt.Errorf("failed to store thumbnail: %w", err)
	}
	return nil
}

// storeThumbnail writes a thumbnail under a temporary name first, so that no partial
// file is ever visible. The name is unique, because the grid and Find Duplicates can
// both create the thumbnail of a photo at the same time.
func storeThumbnail(thumb image.Image, thumbPath string) error {
	f, err := os.CreateTemp(filepath.Dir(thumbPath), "thumb-*.tmp") // readable only by the user
	if err != nil {
		return fmt.Errorf("failed to create thumbnail file: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already if all went well

	if err := jpeg.Encode(f, thumb, &jpeg.Options{Quality: 80}); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to encode thumbnail: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close thumbnail file: %w", err)
	}
	if err := os.Rename(f.Name(), thumbPath); err != nil {
		return fmt.Errorf("failed to store thumbnail: %w", err)
	}
	return nil
}

// HEICThumbnail returns the thumbnail of a HEIC/HEIF photo, which Go cannot decode.
// It is taken from cacheDir, or stored there if it is new. Without a cacheDir,
// nothing is stored. It converts with the native decoder where there is one.
func HEICThumbnail(path, cacheDir string) (image.Image, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to inspect photo: %w", err)
	}
	if cacheDir == "" {
		if cacheDir, err = os.MkdirTemp("", "cullsnap-heic-"); err != nil {
			return nil, fmt.Errorf("failed to create temporary folder: %w", err)
		}
		defer func() { _ = os.RemoveAll(cacheDir) }()
	}
	tc := &ThumbCache{cacheDir: cacheDir, useNativeSips: true}
	thumbPath, err := tc.GenerateThumbnail(path, info.ModTime())
	if err != nil {
		return nil, err
	}
	f, err := os.Open(thumbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open thumbnail: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	thumb, err := jpeg.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("failed to decode thumbnail of %s: %w", filepath.Base(path), err)
	}
	return thumb, nil
}

// ThumbResult holds the result of a parallel thumbnail generation.
type ThumbResult struct {
	OriginalPath  string
	ThumbnailPath string
	Error         error
}

// GenerateBatch generates thumbnails for multiple images in parallel using a worker pool.
// numWorkers controls parallelism. progressFn is called for each completed item.
// This function is safe for concurrent use and cleans up goroutines properly.
func (tc *ThumbCache) GenerateBatch(
	ctx context.Context,
	items []struct {
		Path    string
		ModTime time.Time
	},
	numWorkers int,
	progressFn func(completed, total int),
) map[string]string {
	result := make(map[string]string, len(items))
	var resultMu sync.Mutex
	var completed int

	// Work channel — buffered to avoid blocking producers
	work := make(chan struct {
		Path    string
		ModTime time.Time
	}, len(items))

	var wg sync.WaitGroup

	// Start worker goroutines
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range work {
				// Check parent context cancellation between items.
				select {
				case <-ctx.Done():
					return
				default:
				}

				// Check cache first
				thumbPath := tc.GetCachedPath(item.Path, item.ModTime)
				if thumbPath == "" {
					generate := tc.GenerateThumbnail
					if tc.generate != nil {
						generate = tc.generate
					}
					// A photo that makes a decoder panic must not end the app.
					err := safely.Do("thumbnail generation", func() (err error) {
						thumbPath, err = generate(item.Path, item.ModTime)
						return err
					})
					if err != nil {
						logger.Log.Warn("image: thumbnail generation failed",
							"path", item.Path,
							"error", err,
						)
						thumbPath = ""
					}
				}

				resultMu.Lock()
				if thumbPath != "" {
					result[item.Path] = thumbPath
				} else {
					logger.Log.Warn("Thumbnail failed, will use original", "file", filepath.Base(item.Path))
				}
				completed++
				c := completed
				resultMu.Unlock()

				if progressFn != nil {
					progressFn(c, len(items))
				}
			}
		}()
	}

	// Feed work
	for _, item := range items {
		work <- item
	}
	close(work)

	// Wait for all workers to complete
	wg.Wait()

	// Go would keep the memory of the full photos until its next collection, which can be
	// minutes away while the app is idle.
	debug.FreeOSMemory()

	logger.Log.Info("Batch thumbnail generation complete", "total", len(items), "cached", len(result), "failed", len(items)-len(result))
	return result
}
