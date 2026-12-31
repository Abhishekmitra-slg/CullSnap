// Package outbound makes the only copy of a photo that may leave the computer.
//
// The copy is encoded from decoded pixels, so no metadata, colour profile,
// embedded thumbnail, file name or path of the original can come along with it.
package outbound

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"

	"github.com/disintegration/imaging"
)

// ContentVersion says what a picture holds. Raise it if a picture ever shows more
// than before (larger, or with metadata): everyone is then asked again.
const ContentVersion = 1

const (
	// LongEdge is the longest side, in pixels, of a picture sent with the person's own key.
	LongEdge = 1024
	// MaxLongEdge is the longest side a picture may have: what the analysis loader delivers.
	MaxLongEdge = 1600

	quality = 85
)

// Source loads a photo upright. In the app this is ThumbCache.LoadForAnalysis.
type Source func(ctx context.Context, path string) (image.Image, error)

// Picture is the copy of a photo that may be sent.
type Picture struct {
	JPEG          []byte
	Width, Height int
}

// Make loads a photo and encodes it from its pixels alone, so nothing of the
// original file but the picture itself can come along. The picture is never
// enlarged, and transparent parts become white. longEdge must be in
// 1..MaxLongEdge. If load fails, its error is wrapped; that error may name the
// file, so it must not be sent anywhere.
func Make(ctx context.Context, load Source, path string, longEdge int) (Picture, error) {
	if load == nil {
		return Picture{}, errors.New("outbound: no photo loader")
	}
	if longEdge < 1 || longEdge > MaxLongEdge {
		return Picture{}, fmt.Errorf("outbound: long edge %d is outside 1..%d", longEdge, MaxLongEdge)
	}
	if err := ctx.Err(); err != nil {
		return Picture{}, err
	}

	photo, err := load(ctx, path)
	if err != nil {
		return Picture{}, fmt.Errorf("outbound: load photo: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Picture{}, err
	}
	if photo == nil || photo.Bounds().Empty() {
		return Picture{}, errors.New("outbound: the loaded photo is empty")
	}

	small := flatten(imaging.Fit(photo, longEdge, longEdge, imaging.Lanczos))

	var out bytes.Buffer
	if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: quality}); err != nil {
		return Picture{}, fmt.Errorf("outbound: encode picture: %w", err)
	}

	size := small.Bounds().Size()
	logger.Log.Debug("outbound: picture made", "width", size.X, "height", size.Y, "bytes", out.Len())
	return Picture{JPEG: out.Bytes(), Width: size.X, Height: size.Y}, nil
}

// flatten puts a picture onto white, because JPEG has no transparency and would
// show transparent parts black.
func flatten(img image.Image) *image.RGBA {
	bounds := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, bounds.Min, draw.Over)
	return flat
}
