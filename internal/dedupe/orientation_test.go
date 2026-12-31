package dedupe

import (
	"bytes"
	cullImage "cullsnap/internal/image"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/corona10/goimagehash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A photo taken on its side must look the same to the search whether or not its
// thumbnail is there.
func TestPortraitPhoto_IsReadAlikeWithAndWithoutThumbnail(t *testing.T) {
	picture := image.NewGray(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			picture.SetGray(x, y, color.Gray{Y: uint8((x/2 + y/8) % 256)})
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, picture, nil))
	// An Exif note that the camera was turned a quarter.
	exif := binary.LittleEndian.AppendUint32([]byte("Exif\x00\x00II*\x00"), 8)
	exif = append(exif, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0)
	data := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(exif)+2))
	data = append(append(data, exif...), encoded.Bytes()[2:]...)
	path := filepath.Join(t.TempDir(), "portrait.jpg")
	require.NoError(t, os.WriteFile(path, data, 0o600))

	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	_, err = cache.GenerateThumbnail(path, info.ModTime())
	require.NoError(t, err)
	empty := t.TempDir()

	distance := func(a, b *goimagehash.ImageHash) int {
		d, err := a.Distance(b)
		require.NoError(t, err)
		return d
	}
	hit, err := hashImageFromThumbnail(path, cache.CacheDir())
	require.NoError(t, err)
	miss, err := hashImageFromThumbnail(path, empty)
	require.NoError(t, err)
	without, err := hashImage(path)
	require.NoError(t, err)
	assert.LessOrEqual(t, distance(hit, miss), 2)
	assert.LessOrEqual(t, distance(hit, without), 2)

	for _, dir := range []string{cache.CacheDir(), empty, ""} {
		loaded, err := loadQualityImage(path, dir)
		require.NoError(t, err)
		assert.Equal(t, image.Pt(300, 450), loaded.Bounds().Size(), "cache %q", dir)
	}
}
