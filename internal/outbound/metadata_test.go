// An external test, so that it can use the app's real photo loader. The package
// itself imports nothing of CullSnap but logger.
package outbound_test

import (
	"bytes"
	"context"
	cullimage "cullsnap/internal/image"
	"cullsnap/internal/outbound"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	serialMarker = "SERIAL-CN0042917"
	ownerMarker  = "OWNER-Ada-Example"
	xmpMarker    = "XMP-SecretCity"
	iccMarker    = "ICC-SecretProfile"
	noteMarker   = "COMMENT-SecretNote"
	dirMarker    = "SecretShootFolder"
	fileMarker   = "SecretClientName"
)

// gpsLatitude is 52 degrees 31 minutes 12.3456 seconds as three rationals.
var gpsLatitude = func() []byte {
	var out []byte
	for _, v := range []uint32{52, 1, 31, 1, 123456, 10000} {
		out = binary.LittleEndian.AppendUint32(out, v)
	}
	return out
}()

// redLeft returns a picture that is red on the left and blue on the right.
func redLeft(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, width/2, height), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, nil))
	return out.Bytes()
}

type entry struct {
	tag, typ uint16
	count    uint32
	data     []byte // stored in the entry if at most 4 bytes, else after the directory
}

// directory returns a little-endian TIFF directory that starts at offset.
func directory(offset int, next uint32, entries []entry) []byte {
	order := binary.LittleEndian
	out := order.AppendUint16(nil, uint16(len(entries)))
	after := offset + 2 + 12*len(entries) + 4
	var extra []byte
	for _, e := range entries {
		out = order.AppendUint32(order.AppendUint16(order.AppendUint16(out, e.tag), e.typ), e.count)
		if len(e.data) <= 4 {
			var inline [4]byte
			copy(inline[:], e.data)
			out = append(out, inline[:]...)
			continue
		}
		out = order.AppendUint32(out, uint32(after+len(extra)))
		extra = append(extra, e.data...)
	}
	return append(order.AppendUint32(out, next), extra...)
}

func long(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func text(tag uint16, s string) entry {
	return entry{tag, 2, uint32(len(s) + 1), append([]byte(s), 0)}
}

// exifBlock holds orientation 6 (turn a quarter to the right), owner, serial
// number, GPS position and an embedded thumbnail.
func exifBlock(thumbnail []byte) []byte {
	// Offsets count from the TIFF header. IFD0 is at 8; the others follow it, and
	// their positions are known once their lengths are.
	build := func(exifAt, gpsAt, thumbDirAt int) (ifd0, exifIFD, gpsIFD, ifd1 []byte) {
		ifd0 = directory(8, uint32(thumbDirAt), []entry{
			{0x0112, 3, 1, []byte{6, 0}},
			text(0x013B, ownerMarker), // Artist
			{0x8769, 4, 1, long(uint32(exifAt))},
			{0x8825, 4, 1, long(uint32(gpsAt))},
		})
		exifIFD = directory(exifAt, 0, []entry{
			text(0xA430, ownerMarker),  // CameraOwnerName
			text(0xA431, serialMarker), // BodySerialNumber
		})
		gpsIFD = directory(gpsAt, 0, []entry{
			text(0x0001, "N"),
			{0x0002, 5, 3, gpsLatitude},
		})
		thumbAt := thumbDirAt + 2 + 2*12 + 4
		ifd1 = append(directory(thumbDirAt, 0, []entry{
			{0x0201, 4, 1, long(uint32(thumbAt))},
			{0x0202, 4, 1, long(uint32(len(thumbnail)))},
		}), thumbnail...)
		return ifd0, exifIFD, gpsIFD, ifd1
	}
	ifd0, exifIFD, gpsIFD, _ := build(0, 0, 0)
	exifAt := 8 + len(ifd0)
	gpsAt := exifAt + len(exifIFD)
	ifd0, exifIFD, gpsIFD, ifd1 := build(exifAt, gpsAt, gpsAt+len(gpsIFD))

	out := append([]byte("Exif\x00\x00II*\x00"), long(8)...)
	for _, part := range [][]byte{ifd0, exifIFD, gpsIFD, ifd1} {
		out = append(out, part...)
	}
	return out
}

func segment(marker byte, data []byte) []byte {
	out := binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(data)+2))
	return append(out, data...)
}

// loadedJPEG is a photo with everything that must not leave the computer.
func loadedJPEG(t *testing.T, thumbnail []byte) []byte {
	t.Helper()
	main := redLeft(t, 1800, 1200)
	out := []byte{0xFF, 0xD8}
	out = append(out, segment(0xE1, exifBlock(thumbnail))...)
	out = append(out, segment(0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>"+xmpMarker+serialMarker+"</x:xmpmeta>"))...)
	out = append(out, segment(0xE2, []byte("ICC_PROFILE\x00\x01\x01"+iccMarker))...)
	out = append(out, segment(0xFE, []byte(noteMarker))...)
	return append(out, main[2:]...)
}

// segments names every marker of a JPEG, including any behind the picture data.
func segments(t *testing.T, data []byte) []string {
	t.Helper()
	require.True(t, bytes.HasPrefix(data, []byte{0xFF, 0xD8}), "no SOI")
	names := []string{"SOI"}
	name := map[byte]string{0xDB: "DQT", 0xC0: "SOF", 0xC1: "SOF", 0xC2: "SOF", 0xC4: "DHT", 0xDA: "SOS"}
	i := 2
	for i < len(data) {
		require.Equal(t, byte(0xFF), data[i], "no marker at %d", i)
		require.Less(t, i+1, len(data))
		marker := data[i+1]
		if marker == 0xD9 {
			require.Equal(t, len(data), i+2, "bytes follow EOI")
			return append(names, "EOI")
		}
		n, ok := name[marker]
		require.True(t, ok, "unexpected segment %#x", marker)
		names = append(names, n)
		require.LessOrEqual(t, i+4, len(data))
		i += 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if marker != 0xDA {
			continue
		}
		// The picture data ends at the first marker that is neither a stuffed
		// byte nor a restart.
		for i+1 < len(data) && (data[i] != 0xFF || data[i+1] == 0x00 || (data[i+1] >= 0xD0 && data[i+1] <= 0xD7)) {
			i++
		}
	}
	t.Fatal("no EOI")
	return nil
}

func TestMake_LeavesMetadataBehind(t *testing.T) {
	thumbnail := redLeft(t, 160, 120)
	photo := loadedJPEG(t, thumbnail)

	dir := filepath.Join(t.TempDir(), dirMarker)
	require.NoError(t, os.Mkdir(dir, 0o700))
	path := filepath.Join(dir, fileMarker+".jpg")
	require.NoError(t, os.WriteFile(path, photo, 0o600))

	forbidden := map[string][]byte{
		"serial number": []byte(serialMarker),
		"owner":         []byte(ownerMarker),
		"GPS position":  gpsLatitude,
		"Exif":          []byte("Exif"),
		"XMP":           []byte(xmpMarker),
		"XMP namespace": []byte("ns.adobe.com"),
		"ICC header":    []byte("ICC_PROFILE"),
		"ICC profile":   []byte(iccMarker),
		"comment":       []byte(noteMarker),
		"folder":        []byte(dirMarker),
		"file name":     []byte(fileMarker),
		"thumbnail":     thumbnail[len(thumbnail)-64:],
	}
	for _, name := range []string{"serial number", "owner", "GPS position", "Exif", "XMP", "ICC profile", "comment", "thumbnail"} {
		require.True(t, bytes.Contains(photo, forbidden[name]), "the test photo lacks its %s", name)
	}

	thumbs, err := cullimage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	load := func(_ context.Context, path string) (image.Image, error) { return thumbs.LoadForAnalysis(path) }

	for _, edge := range []int{outbound.LongEdge, outbound.MaxLongEdge} {
		got, err := outbound.Make(context.Background(), load, path, edge)
		require.NoError(t, err)

		markers := segments(t, got.JPEG)
		assert.Subset(t, []string{"SOI", "DQT", "SOF", "DHT", "SOS", "EOI"}, markers)
		assert.Subset(t, markers, []string{"SOI", "DQT", "SOF", "DHT", "SOS", "EOI"})
		for name, value := range forbidden {
			assert.False(t, bytes.Contains(got.JPEG, value), "the picture holds the %s", name)
		}

		// The photo was held on its side: the picture is upright, red on top.
		assert.Equal(t, edge, got.Height)
		assert.InDelta(t, edge*2/3, got.Width, 1)
		img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
		require.NoError(t, err)
		r, _, b, _ := img.At(got.Width/2, got.Height/4).RGBA()
		assert.Greater(t, r, b, "the top is not red")
		r, _, b, _ = img.At(got.Width/2, got.Height*3/4).RGBA()
		assert.Greater(t, b, r, "the bottom is not blue")
	}
}
