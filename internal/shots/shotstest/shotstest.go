// Package shotstest builds the files of Live Photos for tests of the packages that
// have to keep a photo and its video together.
package shotstest

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// Two identifiers as Apple writes them into the files of a Live Photo.
const (
	LiveID  = "4C3A9F1E-7B2D-4E58-9A31-0D6F2B8C1A77"
	OtherID = "00000000-1111-2222-3333-444444444444"
)

// AppleMakerNote builds the maker note of an iPhone photo with one entry.
func AppleMakerNote(order binary.AppendByteOrder, id string) []byte {
	mark := "MM"
	if order == binary.LittleEndian {
		mark = "II"
	}
	const valueAt = 16 + 12 + 4
	note := append([]byte("Apple iOS\x00\x00\x01"), mark...)
	note = order.AppendUint16(note, 1)
	note = order.AppendUint16(note, 0x0011)            // content identifier
	note = order.AppendUint16(note, 2)                 // ASCII
	note = order.AppendUint32(note, uint32(len(id)+1)) //nolint:gosec // short test string
	note = order.AppendUint32(note, valueAt)
	note = order.AppendUint32(note, 0) // no next directory
	return append(append(note, id...), 0)
}

// LiveJPEG builds a JPEG whose EXIF data holds the maker note of a Live Photo.
func LiveJPEG(t *testing.T, id string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 90, 80))
	for y := range 80 {
		for x := range 90 {
			img.Set(x, y, color.RGBA{uint8(x * 2), uint8(y * 3), 90, 255}) //nolint:gosec // small values
		}
	}
	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, img, nil))

	note := AppleMakerNote(binary.BigEndian, id)
	be := binary.BigEndian
	// A TIFF structure with the EXIF directory, which holds only the maker note.
	tiff := []byte("MM\x00*")
	tiff = be.AppendUint32(tiff, 8)
	tiff = be.AppendUint16(tiff, 1)
	tiff = be.AppendUint16(tiff, 0x8769) // EXIF directory
	tiff = be.AppendUint16(tiff, 4)
	tiff = be.AppendUint32(tiff, 1)
	tiff = be.AppendUint32(tiff, 26)
	tiff = be.AppendUint32(tiff, 0)
	tiff = be.AppendUint16(tiff, 1)
	tiff = be.AppendUint16(tiff, 0x927C) // maker note
	tiff = be.AppendUint16(tiff, 7)
	tiff = be.AppendUint32(tiff, uint32(len(note))) //nolint:gosec // short test data
	tiff = be.AppendUint32(tiff, 44)
	tiff = be.AppendUint32(tiff, 0)
	tiff = append(tiff, note...)

	segment := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = be.AppendUint16(out, uint16(len(segment)+2)) //nolint:gosec // short test data
	out = append(out, segment...)
	return append(out, picture.Bytes()[2:]...)
}

// Box builds one box of a QuickTime or MP4 file.
func Box(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8)) //nolint:gosec // short test data
	return append(append(out, kind...), body...)
}

// LiveMOV builds a video with the identifier in its metadata. version is what MP4
// puts in front of the boxes of "meta" and QuickTime leaves out.
func LiveMOV(id string, version []byte) []byte {
	be := binary.BigEndian
	key := func(name string) []byte {
		out := be.AppendUint32(nil, uint32(len(name)+8)) //nolint:gosec // short test data
		return append(append(out, "mdta"...), name...)
	}
	keys := Box("keys", []byte{0, 0, 0, 0}, be.AppendUint32(nil, 2),
		key("com.apple.quicktime.make"), key("com.apple.quicktime.content.identifier"))
	item := func(index uint32, value string) []byte {
		return Box(string(be.AppendUint32(nil, index)), Box("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(value)))
	}
	meta := Box("meta", version, Box("hdlr", make([]byte, 8), []byte("mdta"), make([]byte, 13)),
		keys, Box("ilst", item(1, "Apple"), item(2, id)))
	// An iPhone writes the video data first and the metadata after it.
	return slices.Concat(Box("ftyp", []byte("qt  \x00\x00\x00\x00qt  ")), Box("mdat", make([]byte, 1000)),
		Box("moov", Box("mvhd", make([]byte, 100)), meta))
}

// InUserData builds a video laid out as FFmpeg writes it.
func InUserData(id string) []byte {
	whole := LiveMOV(id, []byte{0, 0, 0, 0})
	at := bytes.Index(whole, []byte("meta")) - 4
	moov := bytes.Index(whole, []byte("moov")) - 4
	return slices.Concat(whole[:moov], Box("moov", Box("mvhd", make([]byte, 100)), Box("udta", whole[at:])))
}
