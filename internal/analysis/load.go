package analysis

import (
	"context"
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
func (r *Runner) loadPhotoForScoring(ctx context.Context, photoPath string) (img, detail image.Image, err error) {
	if r.thumbs() != nil {
		detail, err = r.thumbs().LoadForAnalysis(ctx, photoPath)
		if err == nil {
			return imaging.Resize(detail, ScoringWidth, 0, imaging.Box), detail, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err() // stopped: the thumbnail is no substitute
		}
		logger.Log.Warn("analysis: using the thumbnail for scoring", "path", photoPath, "error", err)
	}

	f, err := r.openThumbnailOrPhoto(photoPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck // read-only
	decoded, err := cullImage.Decode(f)
	if err != nil {
		return nil, nil, fmt.Errorf("decode image: %w", err)
	}
	img = imaging.Resize(decoded, ScoringWidth, 0, imaging.Box)
	return img, img, nil
}

// openThumbnailOrPhoto opens a photo file for scoring, preferring the cached thumbnail.
func (r *Runner) openThumbnailOrPhoto(photoPath string) (*os.File, error) {
	// Try the thumbnail cache first — it's a 300px JPEG that's fast to decode
	// and already handles RAW/HEIC conversion.
	if r.thumbs() != nil {
		info, err := os.Stat(photoPath)
		if err == nil {
			thumbPath := r.thumbs().GetCachedPath(photoPath, info.ModTime())
			if thumbPath != "" {
				f, readErr := os.Open(thumbPath) //nolint:gosec // trusted internal path
				if readErr == nil {
					logger.Log.Debug("analysis: scoring from cached thumbnail", "path", photoPath)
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

	logger.Log.Debug("analysis: scoring from original file", "path", photoPath)
	return f, nil
}
