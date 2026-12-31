package dedupe

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// heifBox is one box of a HEIF file: its length, its kind and its content.
func heifBox(kind string, content ...[]byte) []byte {
	length := 8
	for _, part := range content {
		length += len(part)
	}
	out := append(binary.BigEndian.AppendUint32(nil, uint32(length)), kind...)
	for _, part := range content {
		out = append(out, part...)
	}
	return out
}

// heifWithEXIF is the least a HEIF photo needs for its camera details to be read: a
// main picture with a size, and an Exif item that holds a TIFF structure.
func heifWithEXIF(tiff []byte) []byte {
	number := func(n int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(n)) }
	long := func(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }
	full := []byte{0, 0, 0, 0} // version and flags
	entry := func(id int, kind string) []byte {
		return heifBox("infe", []byte{2, 0, 0, 0}, number(id), number(0), []byte(kind), []byte{0})
	}
	item := append(long(0), tiff...) // nothing to skip before the TIFF structure

	file := func(at int) []byte {
		ftyp := heifBox("ftyp", []byte("heic"), long(0), []byte("mif1heic"))
		meta := heifBox("meta", full,
			heifBox("pitm", full, number(1)),
			heifBox("iinf", full, number(2), entry(1, "hvc1"), entry(2, "Exif")),
			heifBox("iloc", full, []byte{0x44, 0}, number(1),
				number(2), number(0), number(1), long(at), long(len(item))),
			heifBox("iprp",
				heifBox("ipco", heifBox("ispe", full, long(64), long(48))),
				heifBox("ipma", full, long(1), number(1), []byte{1, 1})))
		return append(ftyp, meta...)
	}
	head := file(0)
	return append(file(len(head)+8), heifBox("mdat", item)...)
}

// cameraTIFF names a maker and a model, as an iPhone photo does.
func cameraTIFF() []byte {
	order := binary.LittleEndian
	out := append([]byte("II*\x00"), 8, 0, 0, 0)
	texts := []string{"Apple\x00", "iPhone 15\x00"}
	at := len(out) + 2 + 12*len(texts) + 4
	out = order.AppendUint16(out, uint16(len(texts)))
	for i, tag := range []uint16{0x010F, 0x0110} {
		out = order.AppendUint16(out, tag)
		out = order.AppendUint16(out, 2) // ASCII
		out = order.AppendUint32(out, uint32(len(texts[i])))
		out = order.AppendUint32(out, uint32(at))
		at += len(texts[i])
	}
	out = order.AppendUint32(out, 0)
	for _, text := range texts {
		out = append(out, text...)
	}
	return out
}

func TestExtractFullEXIF_HEIC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "IMG_0001.HEIC")
	require.NoError(t, os.WriteFile(path, heifWithEXIF(cameraTIFF()), 0o600))

	info, err := ExtractFullEXIF(path)

	require.NoError(t, err)
	assert.Equal(t, "Apple iPhone 15", info.Camera)
}
