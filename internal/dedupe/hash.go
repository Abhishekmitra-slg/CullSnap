package dedupe

import (
	"context"
	"cullsnap/internal/filemove"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"cullsnap/internal/shots"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/corona10/goimagehash"
	"golang.org/x/sync/errgroup"
)

// DuplicatesDirName is the subfolder that receives moved duplicates.
const DuplicatesDirName = filemove.DuplicatesFolder

// IsDuplicatesDir reports whether a folder name refers to the duplicates folder.
func IsDuplicatesDir(name string) bool {
	return filemove.IsFolder(name, DuplicatesDirName)
}

// PhotoInfo holds deduplication info for a single photo.
type PhotoInfo struct {
	Path       string
	Companions []string // other photo files of the same shot, such as the RAW next to a JPEG
	Sidecars   []string // other files that move with the shot: edits (.xmp) and a Live Photo's video
	Hash       *goimagehash.ImageHash
	IsUnique   bool
	KeepReason string    // why the photo is the one to keep, in the words the window shows
	GroupID    string    // used to bind duplicate photos together
	DateTaken  time.Time // cached EXIF date
	HasDate    bool      // whether DateTaken is valid
}

// PhotoFiles returns the viewable files of the photo: Path first, then its companions.
func (p *PhotoInfo) PhotoFiles() []string {
	return append([]string{p.Path}, p.Companions...)
}

// Files returns every file that has to move with the photo, edit files and a Live
// Photo's video included.
func (p *PhotoInfo) Files() []string {
	return append(p.PhotoFiles(), p.Sidecars...)
}

// groupPhotos turns the files found by a scan into the photos to compare. Whatever
// belongs to one shot is one photo, because comparing its files with each other
// would always report a duplicate and split them up.
func groupPhotos(ctx context.Context, paths, sidecars, otherFiles []string) ([]*PhotoInfo, error) {
	found, err := shots.Group(ctx, paths, sidecars, otherFiles)
	if err != nil {
		return nil, fmt.Errorf("failed to group files into photos: %w", err)
	}
	photos := make([]*PhotoInfo, 0, len(found))
	for _, shot := range found {
		photos = append(photos, &PhotoInfo{
			Path:       shot.Photo,
			Companions: shot.Companions,
			Sidecars:   slices.Concat(shot.LiveVideos, shot.Sidecars),
		})
	}
	return photos, nil
}

// Group similar images based on perceptual hash.
type DuplicateGroup struct {
	Photos []*PhotoInfo
}

// hashImage concurrently loads a downscaled image and computes its difference hash safely.
func hashImage(path string) (result *goimagehash.ImageHash, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	var img image.Image

	switch {
	case raw.IsHEICExt(ext):
		thumb, thumbErr := cullImage.HEICThumbnail(path, "")
		if thumbErr != nil {
			return nil, thumbErr
		}
		img = thumb
	case raw.IsRAWExt(ext):
		previewBytes, extractErr := raw.ExtractPreview(path)
		if extractErr != nil {
			return nil, fmt.Errorf("RAW preview extraction failed: %w", extractErr)
		}
		decoded, decErr := cullImage.DecodeRAWThumbnail(previewBytes)
		if decErr != nil {
			return nil, fmt.Errorf("failed to decode RAW preview: %w", decErr)
		}
		img = decoded
	default:
		// The same picture as in the thumbnail cache, upright, so that a photo is
		// hashed alike whether or not its thumbnail is there.
		thumb, thumbErr := cullImage.GetThumbnail(path)
		if thumbErr != nil {
			return nil, fmt.Errorf("failed to decode image %s: %w", path, thumbErr)
		}
		img = thumb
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
	if raw.IsHEICExt(filepath.Ext(originalPath)) {
		thumb, err := cullImage.HEICThumbnail(originalPath, thumbnailDir)
		if err != nil {
			return nil, err
		}
		return goimagehash.DifferenceHash(thumb)
	}

	info, err := os.Stat(originalPath)
	if err != nil {
		return hashImage(originalPath)
	}

	// Cache key matches ThumbCache.cacheKey: MD5 of "path_modTimeUnixNano"
	thumbPath := filepath.Join(thumbnailDir, cullImage.ThumbName(originalPath, info.ModTime()))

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

// hashPhoto computes the hash of a photo from the first of its files that can be
// read, and makes that file represent the photo. A HEIC needs an external decoder,
// so it can fail where the RAW next to it works.
func hashPhoto(photo *PhotoInfo, thumbnailDir string) error {
	var errs []error
	for i, path := range photo.PhotoFiles() {
		hash, err := hashImageFromThumbnail(path, thumbnailDir)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		photo.Hash = hash
		if i > 0 {
			photo.Path, photo.Companions[i-1] = path, photo.Path
		}
		return nil
	}
	return errors.Join(errs...)
}

// FindDuplicates scans a directory concurrently, hashes them, and groups by similarity.
// similarityThreshold controls the hamming distance allowed (e.g., 5-10 for dHash)
func FindDuplicates(ctx context.Context, dirPath string, similarityThreshold int, thumbnailDir string, progressCallback func(current, total int, message string)) ([]*DuplicateGroup, error) {
	var paths, sidecars, otherFiles []string

	extensions := raw.ImageExtensions()

	// 1. Discover all images
	err := filepath.WalkDir(dirPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip errors in walk gracefully
		}
		// Photos moved by an earlier run are already dealt with. Including them would
		// move them one folder deeper each time.
		// Rejected photos are left out too, unless the user opened their folder.
		if d.IsDir() && (IsDuplicatesDir(d.Name()) || path != dirPath && filemove.IsOwnFolder(d.Name())) {
			if logger.Log != nil {
				logger.Log.Debug("dedupe: skipping folder of moved photos", "path", path)
			}
			return filepath.SkipDir
		}
		// The grid does not show hidden entries, so they must not be compared either:
		// a copy in ".Trashes" could be kept while the visible photo is moved away.
		if scanner.IsHidden(dirPath, path) {
			if logger.Log != nil {
				logger.Log.Debug("dedupe: skipping hidden entry", "path", path)
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
		case extensions[strings.ToLower(filepath.Ext(path))]:
			paths = append(paths, path)
		case raw.IsSidecar(path):
			sidecars = append(sidecars, path)
		default:
			otherFiles = append(otherFiles, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 2. Hash images concurrently
	photos, err := groupPhotos(ctx, paths, sidecars, otherFiles)
	if err != nil {
		return nil, err
	}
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

			if err := hashPhoto(photo, thumbnailDir); err != nil {
				if logger.Log != nil {
					logger.Log.Warn("dedupe: photo cannot be compared", "path", photo.Path, "error", err)
				}
				// Skipping corrupted files gracefully instead of failing entire batch
				count := atomic.AddInt32(&processedCount, 1)
				if progressCallback != nil {
					progressCallback(int(count), totalCount, "Hashing images...")
				}
				return nil
			}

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
