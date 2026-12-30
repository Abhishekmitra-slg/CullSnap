package dedupe

import (
	"bytes"
	"context"
	"crypto/md5"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/corona10/goimagehash"
	"golang.org/x/sync/errgroup"
)

// PhotoInfo holds deduplication info for a single photo.
type PhotoInfo struct {
	Path       string
	Companions []string // other photo files of the same shot, such as the RAW next to a JPEG
	Sidecars   []string // edit files (.xmp) that belong to the shot
	Hash       *goimagehash.ImageHash
	IsUnique   bool
	GroupID    string    // used to bind duplicate photos together
	DateTaken  time.Time // cached EXIF date
	HasDate    bool      // whether DateTaken is valid
}

// Group similar images based on perceptual hash.
type DuplicateGroup struct {
	Photos []*PhotoInfo
}

// hashImage concurrently loads a downscaled image and computes its difference hash safely.
func hashImage(path string) (result *goimagehash.ImageHash, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	var img image.Image

	if raw.IsRAWExt(ext) {
		previewBytes, extractErr := raw.ExtractPreview(path)
		if extractErr != nil {
			return nil, fmt.Errorf("RAW preview extraction failed: %w", extractErr)
		}
		decoded, decErr := cullImage.Decode(bytes.NewReader(previewBytes))
		if decErr != nil {
			return nil, fmt.Errorf("failed to decode RAW preview: %w", decErr)
		}
		img = decoded
	} else {
		file, openErr := os.Open(path)
		if openErr != nil {
			return nil, fmt.Errorf("failed to open image %s: %w", path, openErr)
		}
		defer func() {
			if cerr := file.Close(); cerr != nil && err == nil {
				err = cerr
			}
		}()

		decoded, decErr := cullImage.Decode(file)
		if decErr != nil {
			return nil, fmt.Errorf("failed to decode image %s: %w", path, decErr)
		}
		img = decoded
	}

	hash, err := goimagehash.DifferenceHash(img)
	if err != nil {
		return nil, fmt.Errorf("failed to compute dHash for %s: %w", path, err)
	}

	return hash, nil
}

// hashImageFromThumbnail tries to compute a dHash from a cached thumbnail first,
// falling back to the original file on cache miss or decode error.
func hashImageFromThumbnail(originalPath string, thumbnailDir string) (*goimagehash.ImageHash, error) {
	if thumbnailDir == "" {
		return hashImage(originalPath)
	}

	info, err := os.Stat(originalPath)
	if err != nil {
		return hashImage(originalPath)
	}

	// Cache key matches ThumbCache.cacheKey: MD5 of "path_modTimeUnixNano"
	h := md5.Sum([]byte(fmt.Sprintf("%s_%d", originalPath, info.ModTime().UnixNano()))) //nolint:gosec // MD5 used as cache key, not for security
	thumbPath := filepath.Join(thumbnailDir, fmt.Sprintf("%x.jpg", h))

	thumbFile, err := os.Open(thumbPath)
	if err != nil {
		logger.Log.Debug("dedupe: thumbnail cache miss, hashing from original", "path", originalPath)
		return hashImage(originalPath)
	}
	defer func() { _ = thumbFile.Close() }()

	img, err := jpeg.Decode(thumbFile)
	if err != nil {
		return hashImage(originalPath)
	}

	logger.Log.Debug("dedupe: hashing from cached thumbnail", "path", originalPath)
	hash, err := goimagehash.DifferenceHash(img)
	if err != nil {
		return nil, fmt.Errorf("failed to compute dHash for %s: %w", originalPath, err)
	}
	return hash, nil
}

// FindDuplicates scans a directory concurrently, hashes them, and groups by similarity.
// similarityThreshold controls the hamming distance allowed (e.g., 5-10 for dHash)
func FindDuplicates(ctx context.Context, dirPath string, similarityThreshold int, thumbnailDir string, progressCallback func(current, total int, message string)) ([]*DuplicateGroup, error) {
	var paths, sidecars, otherMedia []string

	extensions := raw.ImageExtensions()

	// 1. Discover all images
	err := filepath.WalkDir(dirPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip errors in walk gracefully
		}
		// Photos moved by an earlier run are already dealt with. Including them would
		// move them one folder deeper each time.
		if d.IsDir() && IsDuplicatesDir(d.Name()) {
			if logger.Log != nil {
				logger.Log.Debug("dedupe: skipping duplicates folder", "path", path)
			}
			return filepath.SkipDir
		}
		switch {
		case d.IsDir():
		case extensions[strings.ToLower(filepath.Ext(path))]:
			paths = append(paths, path)
		case raw.IsSidecar(path):
			sidecars = append(sidecars, path)
		case scanner.IsMediaFile(path):
			otherMedia = append(otherMedia, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 2. Hash images concurrently
	photos := groupShots(paths)
	attachSidecars(photos, sidecars, otherMedia)
	g := new(errgroup.Group)
	g.SetLimit(runtime.NumCPU()) // Limit concurrency to avoid memory exhaustion

	var processedCount int32
	totalCount := len(photos)
	if progressCallback != nil {
		progressCallback(0, totalCount, "Hashing images...")
	}

	for _, photo := range photos {
		g.Go(func() error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			hash, err := hashImageFromThumbnail(photo.Path, thumbnailDir)
			if err != nil {
				// Skipping corrupted files gracefully instead of failing entire batch
				count := atomic.AddInt32(&processedCount, 1)
				if progressCallback != nil {
					progressCallback(int(count), totalCount, "Hashing images...")
				}
				return nil
			}
			photo.Hash = hash

			count := atomic.AddInt32(&processedCount, 1)
			if progressCallback != nil {
				progressCallback(int(count), totalCount, "Hashing images...")
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	if progressCallback != nil {
		progressCallback(totalCount, totalCount, "Grouping duplicates...")
	}

	// 3. Group by perceptual similarity
	var groups []*DuplicateGroup
	for _, p := range photos {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		if p.Hash == nil {
			continue // Skip un-hashable images
		}

		matched := false
		for _, g := range groups {
			if len(g.Photos) == 0 {
				continue
			}

			// Compare distance with the first image in the group
			distance, err := p.Hash.Distance(g.Photos[0].Hash)
			if err == nil && distance <= similarityThreshold {
				matched = true
				p.GroupID = g.Photos[0].Path // use first photo path as ID
				g.Photos = append(g.Photos, p)
				break
			}
		}

		if !matched {
			// New group
			newGroup := &DuplicateGroup{Photos: []*PhotoInfo{p}}
			p.GroupID = p.Path
			groups = append(groups, newGroup)
		}
	}

	// Mark Uniques
	var finalGroups []*DuplicateGroup
	for _, g := range groups {
		if len(g.Photos) == 1 {
			g.Photos[0].IsUnique = true
		} else {
			for _, p := range g.Photos {
				p.IsUnique = false
			}
		}
		finalGroups = append(finalGroups, g)
	}

	return finalGroups, nil
}
