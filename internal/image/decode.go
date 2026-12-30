package image

import (
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
)

// maxPixels allows the largest camera photos (about 400 megapixels) and large
// panoramas. The decoders reserve memory for the size a file claims to have.
const maxPixels = 500_000_000

// maxJPEGPixelsPerByte is more than any complete JPEG has: each block of 64 pixels
// takes at least one bit.
const maxJPEGPixelsPerByte = 64 * 8

// ErrTooLarge is returned for a picture that claims an unreasonable size.
var ErrTooLarge = errors.New("picture size is too large")

// Decode decodes a JPEG or PNG after checking the size in its header, so that a
// small damaged or crafted file cannot use up memory.
func Decode(r io.ReadSeeker) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	if pixels > maxPixels || (format == "jpeg" && pixels > size*maxJPEGPixelsPerByte) {
		return nil, fmt.Errorf("%w: %d x %d in %d bytes", ErrTooLarge, cfg.Width, cfg.Height, size)
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(r)
	return img, err
}
