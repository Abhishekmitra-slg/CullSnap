package image

import (
	"bytes"
	"context"
	"cullsnap/internal/heic"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"
)

// analysisMaxSide is the longest side, in pixels, of a photo used for analysis.
// Telling people apart needs faces about 40 pixels high, which the 300px
// thumbnails rarely have. Larger than this only costs time.
const analysisMaxSide = 1600

// LoadForAnalysis reads the photo itself, turned the way the viewer shows it and
// scaled down to analysisMaxSide. RAW files use their embedded preview.
//
// When ctx is done, it returns ctx's error instead of starting or waiting on. A
// HEIC conversion or a decode that is already running may finish first.
func (tc *ThumbCache) LoadForAnalysis(ctx context.Context, path string) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))

	var img image.Image
	var err error
	switch {
	case raw.IsRAWExt(ext):
		// The viewer caches the full picture, which for CR3 is far bigger than
		// analysis needs.
		preview, cacheErr := raw.GetCachedPreview(path)
		if cacheErr != nil || ext == ".cr3" {
			if preview, err = raw.ExtractPreview(path); err != nil {
				return nil, fmt.Errorf("extract RAW preview of %s: %w", filepath.Base(path), err)
			}
		}
		img, err = decodeSmaller(ctx, bytes.NewReader(preview), true, shrinkForAnalysis)
	case ext == ".heic" || ext == ".heif":
		img, err = tc.loadHEIC(ctx, path)
	default:
		img, err = openUpright(ctx, path)
	}
	if err != nil {
		return nil, fmt.Errorf("decode %s for analysis: %w", filepath.Base(path), err)
	}

	logger.Log.Debug("image: loaded photo for analysis", "path", path, "size", img.Bounds().Size())
	return img, nil
}

// loadHEIC converts to a temporary file of its own, because several photos are
// analysed at once and thumbnails may be generated at the same time.
func (tc *ThumbCache) loadHEIC(ctx context.Context, path string) (image.Image, error) {
	dir, err := os.MkdirTemp(tc.cacheDir, "analysis-")
	if err != nil {
		return nil, fmt.Errorf("create temporary folder: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			logger.Log.Warn("image: could not remove temporary folder", "path", dir, "error", err)
		}
	}()

	converted := filepath.Join(dir, "photo.jpg")
	if err := heic.ConvertToJPEG(path, converted, tc.useNativeSips); err != nil {
		return nil, fmt.Errorf("convert HEIC: %w", err)
	}
	return openUpright(ctx, converted)
}

func openUpright(ctx context.Context, path string) (image.Image, error) {
	f, err := os.Open(path) //nolint:gosec // a photo in the folder the user opened
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // read-only
	return decodeSmaller(ctx, f, true, shrinkForAnalysis)
}

func shrinkForAnalysis(img image.Image) image.Image {
	return imaging.Fit(img, analysisMaxSide, analysisMaxSide, imaging.Box)
}
