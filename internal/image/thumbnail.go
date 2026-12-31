package image

import (
	"bytes"
	"context"
	"cullsnap/internal/exif"
	"image"
	"io"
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
			return uprightSmallCopy(thumbImg, f, info.Size()), nil
		}
	}

	// 2. Fallback: Full decode and resize
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}

	return decodeSmaller(context.Background(), f, true, shrinkToThumbnail)
}

// uprightSmallCopy turns the small copy that a camera stored in a photo the way the
// photo says it was held. Cameras store it as the sensor saw it. A program that stored
// it turned already is told by its shape, which then differs from that of the photo.
func uprightSmallCopy(small image.Image, photo io.ReadSeeker, size int64) image.Image {
	at, ok := photo.(io.ReaderAt)
	if !ok {
		return small
	}
	data, err := exif.Decode(at, size)
	if err != nil || data.Orientation < 2 {
		return small
	}
	if data.Orientation >= 5 { // turned by a quarter
		if _, err := photo.Seek(0, io.SeekStart); err != nil {
			return small
		}
		config, _, err := image.DecodeConfig(photo)
		// A square photo has no shape to tell by.
		if err == nil && config.Width != config.Height &&
			(config.Width > config.Height) != (small.Bounds().Dx() > small.Bounds().Dy()) {
			return small
		}
	}
	switch data.Orientation {
	case 2:
		return imaging.FlipH(small)
	case 3:
		return imaging.Rotate180(small)
	case 4:
		return imaging.FlipV(small)
	case 5:
		return imaging.Transpose(small)
	case 6:
		return imaging.Rotate270(small) // imaging turns to the left
	case 7:
		return imaging.Transverse(small)
	default:
		return imaging.Rotate90(small)
	}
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
