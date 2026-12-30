package image

import (
	"bytes"
	"context"
	"cullsnap/internal/exif"
	"image"
	"os"

	"github.com/disintegration/imaging"
)

// GetThumbnail generates a thumbnail for the image at the given path.
// It attempts to extract the embedded thumbnail from EXIF data first (fast),
// and falls back to decoding and resizing the image (slow).
func GetThumbnail(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only

	// 1. Try to extract embedded thumbnail from EXIF
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	thumbData, err := exif.Thumbnail(f, info.Size())
	if err == nil {
		thumbImg, err := Decode(bytes.NewReader(thumbData))
		if err == nil {
			// Success! We extracted the embedded preview.
			// We might want to rotate it based on EXIF orientation here,
			// but for now let's just return it.
			// Often embedded thumbnails are already oriented, or we need to handle orientation separately.
			// For simplicity in this step, we return the raw extracted thumb.
			return thumbImg, nil
		}
	}

	// 2. Fallback: Full decode and resize
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}

	return decodeSmaller(context.Background(), f, false, shrinkToThumbnail)
}

// DecodeRAWThumbnail turns the preview of a RAW file into an upright thumbnail,
// within the memory set aside for decoding photos.
func DecodeRAWThumbnail(preview []byte) (image.Image, error) {
	return decodeSmaller(context.Background(), bytes.NewReader(preview), true, shrinkToThumbnail)
}

// shrinkToThumbnail uses Box, the fastest filter, because a folder can hold thousands
// of photos.
func shrinkToThumbnail(img image.Image) image.Image {
	return imaging.Resize(img, 300, 0, imaging.Box)
}
