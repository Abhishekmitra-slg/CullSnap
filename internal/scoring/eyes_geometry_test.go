package scoring

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// frontal is a face of the given size at (100, 100) that looks straight ahead.
func frontal(size int) FaceRegion {
	return FaceRegion{
		BoundingBox: image.Rect(100, 100, 100+size, 100+size),
		Landmarks:   [5][2]float32{{0.3, 0.4}, {0.7, 0.4}, {0.5, 0.6}, {0.35, 0.8}, {0.65, 0.8}},
	}
}

func TestSquareForFace(t *testing.T) {
	square, ok := squareForFace(frontal(100))
	require.True(t, ok)
	assert.Equal(t, point{150, 150}, square.centre)
	assert.InDelta(t, 140, square.side, 1e-9)
	assert.InDelta(t, 0, square.angle, 1e-9)

	tilted := frontal(100)
	tilted.Landmarks[1] = [2]float32{0.7, 0.8} // the left eye as far down as it is across
	tilted.Landmarks[2] = [2]float32{0.5, 0.6}
	square, ok = squareForFace(tilted)
	require.True(t, ok)
	assert.InDelta(t, math.Pi/4, square.angle, 1e-6)

	turned := frontal(100)
	turned.Landmarks[2] = [2]float32{0.68, 0.6}
	small := frontal(minEyeFace - 1)
	noEyes := frontal(100)
	noEyes.Landmarks[1] = noEyes.Landmarks[0]
	for name, face := range map[string]FaceRegion{"turned away": turned, "small": small, "eyes in one place": noEyes} {
		_, ok := squareForFace(face)
		assert.False(t, ok, name)
	}
}

func TestSquareMapsBackToThePicture(t *testing.T) {
	square := faceSquare{centre: point{40, 60}, side: 128, angle: math.Pi / 2}
	// The square is twice as large as what it shows, and turned a quarter.
	assert.InDelta(t, 40, square.toPicture(128, 128).x, 1e-9)
	assert.InDelta(t, 60, square.toPicture(128, 128).y, 1e-9)
	right := square.toPicture(228, 128)
	assert.InDelta(t, 40, right.x, 1e-9)
	assert.InDelta(t, 110, right.y, 1e-9)

	// A dot of the picture is found again where toPicture says.
	img := image.NewGray(image.Rect(0, 0, 200, 200))
	for y := 105; y < 115; y++ {
		for x := 35; x < 45; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	tensor := square.crop(img)
	require.Len(t, tensor, meshInput*meshInput*3)
	assert.InDelta(t, 1, tensor[(128*meshInput+228)*3], 0.01)
	assert.InDelta(t, 0, tensor[(128*meshInput+28)*3], 0.01)
}

func TestSquareForMesh(t *testing.T) {
	points := make([]point, meshPoints)
	for i := range points {
		points[i] = point{50, 50}
	}
	points[0], points[1] = point{10, 20}, point{110, 80}
	points[33], points[263] = point{30, 40}, point{80, 40}
	square := squareForMesh(points)
	assert.Equal(t, point{60, 50}, square.centre)
	assert.InDelta(t, 140, square.side, 1e-9)
	assert.InDelta(t, 0, square.angle, 1e-9)
}

func TestWithoutModels(t *testing.T) {
	assert.Equal(t, "local-pipeline:a+c", withoutModels("local-pipeline:a+b+c", []ModelSpec{{Name: "b"}}))
	assert.Equal(t, "local-pipeline", withoutModels("local-pipeline:b", []ModelSpec{{Name: "b"}}))
}
