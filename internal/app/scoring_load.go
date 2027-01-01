package app

import (
	"context"
	"cullsnap/internal/analysis"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"fmt"
	"image"
	"os"

	"github.com/disintegration/imaging"
)

// loadPhotoForScoring returns a small copy of the photo to measure sharpness on
// and a larger one to find and recognise people in. Both are the thumbnail when
// the photo itself cannot be read.
func (a *App) loadPhotoForScoring(ctx context.Context, photoPath string) (img, detail image.Image, err error) {
	if a.thumbCache != nil {
		detail, err = a.thumbCache.LoadForAnalysis(ctx, photoPath)
		if err == nil {
			return imaging.Resize(detail, analysis.ScoringWidth, 0, imaging.Box), detail, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err() // stopped: the thumbnail is no substitute
		}
		logger.Log.Warn("app: using the thumbnail for scoring", "path", photoPath, "error", err)
	}

	f, err := a.openThumbnailOrPhoto(photoPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck // read-only
	decoded, err := cullImage.Decode(f)
	if err != nil {
		return nil, nil, fmt.Errorf("decode image: %w", err)
	}
	img = imaging.Resize(decoded, analysis.ScoringWidth, 0, imaging.Box)
	return img, img, nil
}

// openThumbnailOrPhoto opens a photo file for scoring, preferring the cached thumbnail.
func (a *App) openThumbnailOrPhoto(photoPath string) (*os.File, error) {
	// Try the thumbnail cache first — it's a 300px JPEG that's fast to decode
	// and already handles RAW/HEIC conversion.
	if a.thumbCache != nil {
		info, err := os.Stat(photoPath)
		if err == nil {
			thumbPath := a.thumbCache.GetCachedPath(photoPath, info.ModTime())
			if thumbPath != "" {
				f, readErr := os.Open(thumbPath) //nolint:gosec // trusted internal path
				if readErr == nil {
					logger.Log.Debug("app: scoring from cached thumbnail", "path", photoPath)
					return f, nil
				}
			}
		}
	}

	// Fallback: read the original file.
	f, err := os.Open(photoPath) //nolint:gosec // trusted internal path
	if err != nil {
		return nil, err
	}

	logger.Log.Debug("app: scoring from original file", "path", photoPath)
	return f, nil
}
