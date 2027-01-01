package logo

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The icon files have to be those of the drawing. Pictures are compared by their
// pixels with a small tolerance, because processors round differently and Go
// versions compress differently.
func TestFilesAreUpToDate(t *testing.T) {
	files, err := Files()
	require.NoError(t, err)
	for path, want := range files {
		t.Run(path, func(t *testing.T) {
			got, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(path)))
			require.NoError(t, err)
			const renew = "run: go run ./tools/logo"
			switch filepath.Ext(path) {
			case ".png":
				assertSamePicture(t, decode(t, want), decode(t, got), renew)
			case ".ico":
				wantPictures, gotPictures := icoPictures(t, want), icoPictures(t, got)
				require.Len(t, gotPictures, len(wantPictures), renew)
				for size, data := range wantPictures {
					if size == 256 {
						assertSamePicture(t, decode(t, data), decode(t, gotPictures[size]), renew)
						continue
					}
					assertSameBytes(t, data, gotPictures[size], renew)
				}
			default:
				unix := func(b []byte) string { return string(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))) }
				assert.Equal(t, unix(want), unix(got), renew)
			}
		})
	}
}

func TestIcon(t *testing.T) {
	for _, size := range windowsSizes {
		icon := Icon(size)
		assert.Zero(t, icon.RGBAAt(0, 0).A, "the corner of %d is transparent", size)
		assert.Equal(t, uint8(0xff), icon.RGBAAt(size/2, size/2).A, "the middle of %d is solid", size)

		// Both colours have to survive in the smallest icon.
		var white, green int
		for y := range size {
			for x := range size {
				switch c := icon.RGBAAt(x, y); {
				case near(c, bladeColor, 24):
					white++
				case near(c, pickedColor, 24):
					green++
				}
			}
		}
		assert.Greater(t, white*100, 12*size*size, "white blades at %d", size)
		assert.Greater(t, green*100, 3*size*size, "the picked blade at %d", size)
	}
}

func TestMacIconKeepsAppleMargin(t *testing.T) {
	icon := MacIcon(1024)
	assert.Equal(t, uint8(0xff), icon.RGBAAt(102, 512).A, "the tile starts after 100 pixels")
	assert.Less(t, icon.RGBAAt(98, 512).A, uint8(0x80), "only shadow lies outside")
	assert.Zero(t, icon.RGBAAt(20, 512).A, "the margin is empty")
}

func near(a, b color.RGBA, by int) bool {
	off := func(p, q uint8) bool { return max(int(p), int(q))-min(int(p), int(q)) > by }
	return !off(a.R, b.R) && !off(a.G, b.G) && !off(a.B, b.B) && !off(a.A, b.A)
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	return img
}

const tolerance = 3

func assertSamePicture(t *testing.T, want, got image.Image, message string) {
	t.Helper()
	require.Equal(t, want.Bounds(), got.Bounds(), message)
	for y := range want.Bounds().Dy() {
		for x := range want.Bounds().Dx() {
			w, g := color.RGBAModel.Convert(want.At(x, y)).(color.RGBA), color.RGBAModel.Convert(got.At(x, y)).(color.RGBA)
			if !near(w, g, tolerance) {
				t.Fatalf("pixel %d, %d is %v instead of %v: %s", x, y, g, w, message)
			}
		}
	}
}

func assertSameBytes(t *testing.T, want, got []byte, message string) {
	t.Helper()
	require.Len(t, got, len(want), message)
	for i := 0; i < len(want); i += 4 {
		// A nearly transparent pixel may be any colour.
		if i >= 40 && i+3 < len(want) && want[i+3] < 16 && got[i+3] < 16 {
			continue
		}
		for j := i; j < min(i+4, len(want)); j++ {
			if max(want[j], got[j])-min(want[j], got[j]) > 16 {
				t.Fatalf("byte %d is %d instead of %d: %s", j, got[j], want[j], message)
			}
		}
	}
}

// icoPictures returns the pictures in an .ico file by their width.
func icoPictures(t *testing.T, data []byte) map[int][]byte {
	t.Helper()
	require.Greater(t, len(data), 6)
	pictures := map[int][]byte{}
	for i := range int(binary.LittleEndian.Uint16(data[4:])) {
		entry := data[6+16*i:]
		size, offset := binary.LittleEndian.Uint32(entry[8:]), binary.LittleEndian.Uint32(entry[12:])
		width := int(entry[0])
		if width == 0 {
			width = 256
		}
		require.LessOrEqual(t, int(offset+size), len(data))
		pictures[width] = data[offset : offset+size]
	}
	return pictures
}
