package raw

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/disintegration/imaging"
)

// orientedTIFF is a TIFF directory that holds only an orientation.
func orientedTIFF(bo binary.ByteOrder, value uint16) []byte {
	buf := make([]byte, 26)
	writeTIFFHeader(buf, bo, tiffMagic, 8)
	bo.PutUint16(buf[8:], 1)
	writeIFDEntry(buf[10:], bo, tagOrientation, 3, 1, 0)
	bo.PutUint16(buf[18:], value)
	return buf
}

// orientedCR3 is a CR3 file with a preview and the given CMT1 orientation.
func orientedCR3(preview []byte, value uint16) []byte {
	cmt1 := buildBMFFBox("CMT1", orientedTIFF(binary.LittleEndian, value))
	metadata := buildUUIDBox(cr3MetadataUUID, cmt1)
	return slices.Concat(buildSyntheticCR3(preview), buildBMFFBox("moov", metadata))
}

// orientedRaw is a little or big endian TIFF-based RAW with one JPEG preview.
func orientedRaw(bo binary.ByteOrder, preview []byte, value uint16) []byte {
	const jpegAt = 64
	buf := make([]byte, jpegAt+len(preview))
	writeTIFFHeader(buf, bo, tiffMagic, 8)
	bo.PutUint16(buf[8:], 3)
	writeIFDEntry(buf[10:], bo, tagJPEGInterchangeFormat, 4, 1, jpegAt)
	writeIFDEntry(buf[22:], bo, tagJPEGInterchangeFormatLen, 4, 1, uint32(len(preview)))
	writeIFDEntry(buf[34:], bo, tagOrientation, 3, 1, 0)
	bo.PutUint16(buf[42:], value)
	copy(buf[jpegAt:], preview)
	return buf
}

func TestExtractPreview_Orientation(t *testing.T) {
	landscape := buildValidJPEG(t, 600, 400)
	portrait := buildValidJPEG(t, 400, 600)

	tests := []struct {
		name, ext     string
		data          []byte
		width, height int // as shown
	}{
		{"cr3 portrait", ".cr3", orientedCR3(landscape, 6), 400, 600},
		{"cr3 other way", ".cr3", orientedCR3(landscape, 8), 400, 600},
		{"cr3 landscape", ".cr3", orientedCR3(landscape, 1), 600, 400},
		{"nef little endian", ".nef", orientedRaw(binary.LittleEndian, landscape, 6), 400, 600},
		{"dng big endian", ".dng", orientedRaw(binary.BigEndian, landscape, 8), 400, 600},
		{"already upright", ".arw", orientedRaw(binary.LittleEndian, portrait, 6), 400, 600},
		{"nonsense value", ".cr2", orientedRaw(binary.LittleEndian, landscape, 99), 600, 400},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeCR3TempFile(t, "test"+tt.ext, tt.data)
			preview, err := ExtractPreview(path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			img, err := imaging.Decode(bytes.NewReader(preview), imaging.AutoOrientation(true))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got := img.Bounds().Size(); got.X != tt.width || got.Y != tt.height {
				t.Fatalf("shown as %dx%d, want %dx%d", got.X, got.Y, tt.width, tt.height)
			}
		})
	}
}

// A preview that already has Exif data is returned exactly as the camera wrote it.
func TestExtractPreview_KeepsOwnExif(t *testing.T) {
	plain := buildValidJPEG(t, 600, 400)
	withExif := orient(writeCR3TempFile(t, "a.cr3", orientedCR3(plain, 3)), ".cr3", plain, nil)
	if bytes.Equal(withExif, plain) {
		t.Fatal("expected an Exif block to be added")
	}

	got, err := ExtractPreview(writeCR3TempFile(t, "b.cr3", orientedCR3(withExif, 6)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, withExif) {
		t.Fatal("preview with its own Exif block was changed")
	}
}
