package image

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memoryPhoto struct{ *bytes.Reader }

func (memoryPhoto) Close() error { return nil }

func photoOpener(data []byte) func() (io.ReadSeekCloser, error) {
	return func() (io.ReadSeekCloser, error) { return memoryPhoto{bytes.NewReader(data)}, nil }
}

func decodeFile(t *testing.T, path string) image.Image {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	return img
}

// difference is the mean difference of the brightness of two pictures of one size.
func difference(a, b image.Image) float64 {
	var sum float64
	size := a.Bounds().Size()
	for y := range size.Y {
		for x := range size.X {
			first, _, _, _ := a.At(a.Bounds().Min.X+x, a.Bounds().Min.Y+y).RGBA()
			second, _, _, _ := b.At(b.Bounds().Min.X+x, b.Bounds().Min.Y+y).RGBA()
			sum += float64(max(first, second)-min(first, second)) / 257
		}
	}
	return sum / float64(size.X*size.Y)
}

func TestFaceCropsHaveThePixelsOfThePhoto(t *testing.T) {
	// In a copy 300 wide: in the middle, and in two corners.
	boxes := []image.Rectangle{image.Rect(130, 80, 170, 120), image.Rect(0, 0, 30, 30), image.Rect(280, 280, 300, 300)}
	for orientation := uint16(1); orientation <= 8; orientation++ {
		data := cameraJPEG(t, orientation, nil)
		upright, err := decodeUpright(bytes.NewReader(data))
		require.NoError(t, err)

		crops, err := FaceCrops(t.Context(), t.TempDir(), "photo", boxes, 300, photoOpener(data))

		require.NoError(t, err)
		require.NotEmpty(t, crops)
		scale := float64(upright.Bounds().Dx()) / 300
		for _, crop := range crops {
			region := faceRegion(boxes[crop.Box], scale, upright.Bounds())
			got := decodeFile(t, crop.File)
			require.Equal(t, region.Size(), got.Bounds().Size(), "orientation %d, face %d", orientation, crop.Box)
			want := image.NewRGBA(image.Rectangle{Max: region.Size()})
			for y := range region.Dy() {
				for x := range region.Dx() {
					want.Set(x, y, upright.At(region.Min.X+x, region.Min.Y+y))
				}
			}
			assert.Less(t, difference(want, got), 4.0, "orientation %d, face %d", orientation, crop.Box)
		}
	}
}

func TestFaceRegion(t *testing.T) {
	bounds := image.Rect(0, 0, 6000, 4000)
	tests := []struct {
		name string
		box  image.Rectangle
		want image.Rectangle
	}{
		{"a small face with its margin", image.Rect(100, 100, 110, 110), image.Rect(1950, 1950, 2250, 2250)},
		{"a large face is cut at its middle, not shrunk", image.Rect(100, 50, 200, 150), image.Rect(2800, 1800, 3200, 2200)},
		{"at the edge it moves inwards", image.Rect(280, 180, 300, 200), image.Rect(5600, 3600, 6000, 4000)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, faceRegion(tt.box, 20, bounds))
		})
	}
}

func TestFaceCrops(t *testing.T) {
	var photo bytes.Buffer
	require.NoError(t, jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 600, 400)), nil))
	var boxes []image.Rectangle
	for side := 10; side <= 80; side += 10 {
		boxes = append(boxes, image.Rect(0, 0, side, side))
	}
	dir := t.TempDir()

	crops, err := FaceCrops(t.Context(), dir, "photo", boxes, 300, photoOpener(photo.Bytes()))

	require.NoError(t, err)
	require.Len(t, crops, MaxFaceCrops)
	assert.Equal(t, 7, crops[0].Box, "the largest face is first")
	assert.Equal(t, 2, crops[5].Box)

	t.Run("include the asked ones whatever their size", func(t *testing.T) {
		// 0 is the smallest of the eight, 7 one of the six anyway.
		all, err := FaceCrops(t.Context(), dir, "photo", boxes, 300, photoOpener(photo.Bytes()), 0, 7)
		require.NoError(t, err)
		require.Len(t, all, MaxFaceCrops+1)
		assert.Equal(t, crops, all[:MaxFaceCrops])
		assert.Equal(t, 0, all[MaxFaceCrops].Box)
		assert.FileExists(t, all[MaxFaceCrops].File)
	})
	t.Run("are kept", func(t *testing.T) {
		again, err := FaceCrops(t.Context(), dir, "photo", boxes, 300, func() (io.ReadSeekCloser, error) {
			t.Fatal("the photo was read again")
			return nil, nil
		})
		require.NoError(t, err)
		assert.Equal(t, crops, again)
	})
	t.Run("are not decoded for a photo that was left", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := FaceCrops(ctx, t.TempDir(), "photo", boxes, 300, photoOpener(photo.Bytes()))
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("say so for a damaged photo", func(t *testing.T) {
		_, err := FaceCrops(t.Context(), t.TempDir(), "photo", boxes, 300, photoOpener([]byte("no picture")))
		require.Error(t, err)
	})
}

func TestFaceCropsKeepTheColorProfile(t *testing.T) {
	var plain bytes.Buffer
	require.NoError(t, jpeg.Encode(&plain, image.NewRGBA(image.Rect(0, 0, 300, 200)), nil))
	// A profile as far as its header goes, which says that it is for RGB.
	body := append([]byte(iccHeader), 1, 1)
	header := make([]byte, 128)
	copy(header[16:], "RGB ")
	body = append(body, header...)
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE2}, uint16(len(body)+2))
	segment = append(segment, body...)
	data := append([]byte{0xFF, 0xD8}, segment...)
	data = append(data, plain.Bytes()[2:]...)

	crops, err := FaceCrops(t.Context(), t.TempDir(), "photo", []image.Rectangle{image.Rect(10, 10, 40, 40)}, 300, photoOpener(data))

	require.NoError(t, err)
	require.Len(t, crops, 1)
	written, err := os.ReadFile(crops[0].File)
	require.NoError(t, err)
	assert.Contains(t, string(written), string(segment))
	assert.Equal(t, color.YCbCrModel, decodeFile(t, crops[0].File).ColorModel())
}
