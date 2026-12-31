package image

import (
	"fmt"
	stdimage "image"
	"os"
)

const (
	// HistogramSteps is how many steps of each curve a histogram has.
	HistogramSteps = 64
	// histogramPixels is about how many pixels are counted. More would not change
	// what the curves show.
	histogramPixels = 500_000
)

// Histogram counts how bright the pixels of the picture in a file are, and how much
// red, green and blue they hold. It returns four curves of HistogramSteps counts
// each, one after the other, in that order.
func Histogram(path string) ([]int, error) {
	f, err := os.Open(path) //nolint:gosec // the caller checks that the photo may be read
	if err != nil {
		return nil, fmt.Errorf("failed to open the picture: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	picture, err := Decode(f)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the picture: %w", err)
	}
	return histogramOf(picture), nil
}

func histogramOf(picture stdimage.Image) []int {
	bounds := picture.Bounds()
	stride := 1
	for bounds.Dx()/stride*(bounds.Dy()/stride) > histogramPixels {
		stride++
	}
	counts := make([]int, 4*HistogramSteps)
	const step = 1 << 16 / HistogramSteps
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stride {
		for x := bounds.Min.X; x < bounds.Max.X; x += stride {
			r, g, b, _ := picture.At(x, y).RGBA()
			// The weights of Rec. 601, which JPEG uses for brightness.
			brightness := (299*r + 587*g + 114*b) / 1000
			for curve, value := range [4]uint32{brightness, r, g, b} {
				counts[curve*HistogramSteps+int(value/step)]++
			}
		}
	}
	return counts
}
