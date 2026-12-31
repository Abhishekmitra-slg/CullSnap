package image

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// leftWhite returns a JPEG whose left half is white and whose right half is black.
func leftWhite(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width / 2 {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, nil))
	return out.Bytes()
}

// cameraJPEG returns a photo as a camera writes it: the picture and its small copy as
// the sensor saw them, and a note on how to turn both.
func cameraJPEG(t *testing.T, orientation uint16, small []byte) []byte {
	t.Helper()
	order := binary.LittleEndian
	entry := func(out []byte, tag, typ uint16, value uint32) []byte {
		out = order.AppendUint16(order.AppendUint16(out, tag), typ)
		return order.AppendUint32(order.AppendUint32(out, 1), value)
	}
	tiff := order.AppendUint32([]byte("II*\x00"), 8)
	tiff = entry(order.AppendUint16(tiff, 1), 0x0112, 3, uint32(orientation))
	tiff = order.AppendUint32(tiff, 26) // the second directory follows
	if small == nil {
		tiff = order.AppendUint32(order.AppendUint16(tiff, 0), 0)
	} else {
		tiff = order.AppendUint16(tiff, 2)
		tiff = entry(tiff, 0x0201, 4, 56)
		tiff = entry(tiff, 0x0202, 4, uint32(len(small)))
		tiff = append(order.AppendUint32(tiff, 0), small...)
	}
	main := leftWhite(t, 600, 400)
	out := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(tiff)+8))
	out = append(append(out, "Exif\x00\x00"...), tiff...)
	return append(out, main[2:]...)
}

func TestGetThumbnail_IsUpright(t *testing.T) {
	bright := func(img image.Image, x, y int) bool {
		r, _, _, _ := img.At(x, y).RGBA()
		return r > 0x8000
	}
	// Turned a quarter to the right, the left half of the stored picture is on top.
	cases := []struct {
		name          string
		orientation   uint16
		small         []byte
		width, height int
	}{
		{"the camera's small copy", 6, leftWhite(t, 160, 120), 120, 160},
		{"no small copy", 6, nil, 300, 450},
		{"a small copy that is turned already", 6, turned(t), 120, 160},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "p.jpg")
			require.NoError(t, os.WriteFile(path, cameraJPEG(t, c.orientation, c.small), 0o600))

			got, err := GetThumbnail(path)

			require.NoError(t, err)
			assert.Equal(t, image.Pt(c.width, c.height), got.Bounds().Size())
			assert.True(t, bright(got, c.width/2, c.height/8), "top")
			assert.False(t, bright(got, c.width/2, c.height*7/8), "bottom")
		})
	}
}

// turned returns a small copy that some programs store upright, with its top half white.
func turned(t *testing.T) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 120, 160))
	for y := range 80 {
		for x := range 120 {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, nil))
	return out.Bytes()
}
