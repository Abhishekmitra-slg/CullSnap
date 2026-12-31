package image

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistogram(t *testing.T) {
	picture := image.NewRGBA(image.Rect(0, 0, 4, 1))
	for x, c := range []color.RGBA{{A: 255}, {255, 255, 255, 255}, {R: 255, A: 255}, {B: 255, A: 255}} {
		picture.Set(x, 0, c)
	}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, picture))

	counts, err := Histogram(context.Background(), bytes.NewReader(encoded.Bytes()))
	require.NoError(t, err)
	require.Len(t, counts, 4*HistogramSteps)
	red := counts[HistogramSteps : 2*HistogramSteps]
	assert.Equal(t, 2, red[0], "black and blue have no red")
	assert.Equal(t, 2, red[HistogramSteps-1], "white and red are full of it")
	brightness := counts[:HistogramSteps]
	assert.Equal(t, 1, brightness[0])
	assert.Equal(t, 1, brightness[HistogramSteps-1])
	assert.Equal(t, 1, brightness[19], "pure red is 0.299 bright")

	_, err = Histogram(context.Background(), strings.NewReader("not a picture"))
	require.Error(t, err)
}

// The original of a large photo is counted only when there is memory for it.
func TestHistogram_WaitsForDecodeMemory(t *testing.T) {
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 10, 10))))
	previous := decodeBudget
	full := newBudget(1000)
	decodeBudget = func() *budget { return full }
	t.Cleanup(func() { decodeBudget = previous })
	require.NoError(t, full.free.Acquire(context.Background(), 1000))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := Histogram(ctx, bytes.NewReader(encoded.Bytes()))

	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestHistogram_SamplesLargePictures(t *testing.T) {
	total := 0
	for _, n := range histogramOf(image.NewRGBA(image.Rect(0, 0, 2000, 1000)))[:HistogramSteps] {
		total += n
	}
	assert.Equal(t, 500_000, total)
}
