package image

import (
	"context"
	"fmt"
	stdimage "image"
	"io"
)

const (
	// HistogramSteps is how many steps of each curve a histogram has.
	HistogramSteps = 64
	// histogramPixels is about how many pixels are counted. More would not change
	// what the curves show.
	histogramPixels = 500_000
)

// Histogram counts how bright the pixels of a picture are, and how much red, green
// and blue they hold. It returns four curves of HistogramSteps counts each, one after
// the other, in that order. The picture is decoded within the memory set aside for
// decoding, since the original of a large photo can be what is counted, and ctx ends
// the wait for it.
func Histogram(ctx context.Context, r io.ReadSeeker) ([]int, error) {
	var counts []int
	_, err := decodeSmaller(ctx, r, false, func(picture stdimage.Image) stdimage.Image {
		counts = histogramOf(picture)
		return nil // only the counts are wanted
	})
	if err != nil {
		return nil, fmt.Errorf("failed to decode the picture: %w", err)
	}
	return counts, nil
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
