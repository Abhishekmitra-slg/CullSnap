package image

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"

	"github.com/disintegration/imaging"
)

// maxPixels allows the largest camera photos (about 400 megapixels) and large
// panoramas. The decoders reserve memory for the size a file claims to have.
const maxPixels = 500_000_000

// maxAspectRatio is far above that of any panorama. Making a very narrow picture as
// wide as a thumbnail would make it extremely tall.
const maxAspectRatio = 100

// ErrTooLarge is returned for a picture that claims an unreasonable size.
var ErrTooLarge = errors.New("unreasonable picture size")

// maxPixelsPerByte returns more pixels per byte of file than any complete picture has.
func maxPixelsPerByte(format string, model color.Model) int64 {
	if format == "jpeg" {
		return 64 * 8 // each block of 64 pixels takes at least one bit
	}
	const maxDeflateRatio = 1032 // PNG compression cannot do better
	switch model {
	case color.RGBA64Model, color.NRGBA64Model:
		return maxDeflateRatio / 4 // at least gray and alpha with 16 bits
	case color.RGBAModel, color.NRGBAModel, color.Gray16Model:
		return maxDeflateRatio / 2 // at least gray and alpha with 8 bits
	}
	return maxDeflateRatio * 8 // gray or palette, at least one bit
}

// Decode decodes a JPEG or PNG after checking the size in its header, so that a
// small damaged or crafted file cannot use up memory.
func Decode(r io.ReadSeeker) (image.Image, error) {
	if _, err := checkSize(r); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(r)
	return img, err
}

// decodeUpright is Decode for pictures that must be turned the way the camera was held.
func decodeUpright(r io.ReadSeeker) (image.Image, error) {
	if _, err := checkSize(r); err != nil {
		return nil, err
	}
	return imaging.Decode(r, imaging.AutoOrientation(true))
}

// checkSize returns the number of pixels, or an error if the picture claims an
// unreasonable size. Unless it fails, it leaves r at the start.
func checkSize(r io.ReadSeeker) (pixels int64, err error) {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return 0, err
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	width, height := int64(cfg.Width), int64(cfg.Height)
	if width*height > maxPixels ||
		width > height*maxAspectRatio || height > width*maxAspectRatio ||
		width*height > size*maxPixelsPerByte(format, cfg.ColorModel) {
		return 0, fmt.Errorf("%w: %d x %d in %d bytes", ErrTooLarge, cfg.Width, cfg.Height, size)
	}
	_, err = r.Seek(0, io.SeekStart)
	return width * height, err
}
