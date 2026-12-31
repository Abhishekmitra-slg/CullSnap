package image

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistogram(t *testing.T) {
	picture := image.NewRGBA(image.Rect(0, 0, 4, 1))
	for x, c := range []color.RGBA{{A: 255}, {255, 255, 255, 255}, {R: 255, A: 255}, {B: 255, A: 255}} {
		picture.Set(x, 0, c)
	}
	path := filepath.Join(t.TempDir(), "p.png")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, picture))
	require.NoError(t, f.Close())

	counts, err := Histogram(path)
	require.NoError(t, err)
	require.Len(t, counts, 4*HistogramSteps)
	red := counts[HistogramSteps : 2*HistogramSteps]
	assert.Equal(t, 2, red[0], "black and blue have no red")
	assert.Equal(t, 2, red[HistogramSteps-1], "white and red are full of it")
	brightness := counts[:HistogramSteps]
	assert.Equal(t, 1, brightness[0])
	assert.Equal(t, 1, brightness[HistogramSteps-1])
	assert.Equal(t, 1, brightness[19], "pure red is 0.299 bright")

	_, err = Histogram(filepath.Join(t.TempDir(), "none.jpg"))
	require.Error(t, err)
}

func TestHistogram_SamplesLargePictures(t *testing.T) {
	total := 0
	for _, n := range histogramOf(image.NewRGBA(image.Rect(0, 0, 2000, 1000)))[:HistogramSteps] {
		total += n
	}
	assert.Equal(t, 500_000, total)
}
