package raw

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type testEntry struct {
	tag          uint16
	count, value uint32
}

// putIFD writes a little-endian IFD with LONG entries at offset.
func putIFD(buf []byte, offset int, entries ...testEntry) {
	bo := binary.LittleEndian
	bo.PutUint16(buf[offset:], uint16(len(entries)))
	for i, e := range entries {
		writeIFDEntry(buf[offset+2+i*12:], bo, e.tag, 4, e.count, e.value)
	}
}

// buildRW2 returns a file whose only preview is in the Panasonic tag.
func buildRW2(tag uint16, jpegData []byte) []byte {
	const jpegAt = 64
	buf := make([]byte, jpegAt+len(jpegData))
	writeTIFFHeader(buf, binary.LittleEndian, rw2Magic, 8)
	putIFD(buf, 8, testEntry{tag, uint32(len(jpegData)), jpegAt})
	copy(buf[jpegAt:], jpegData)
	return buf
}

// buildORF returns a file whose only preview is in the Olympus MakerNote.
// header is the MakerNote header; relative says whether the offsets inside the
// MakerNote count from its start or from the start of the file.
func buildORF(header string, relative bool, jpegData []byte) []byte {
	const (
		exifAt   = 32
		noteAt   = 64
		settings = noteAt + 48
		jpegAt   = noteAt + 96
	)
	base := 0
	if relative {
		base = noteAt
	}
	buf := make([]byte, jpegAt+len(jpegData))
	writeTIFFHeader(buf, binary.LittleEndian, orfMagicOR, 8)
	putIFD(buf, 8, testEntry{tagExifIFD, 1, exifAt})
	putIFD(buf, exifAt, testEntry{tagMakerNote, uint32(len(buf) - noteAt), noteAt})
	copy(buf[noteAt:], header)
	putIFD(buf, noteAt+len(header), testEntry{tagOlympusCameraSettings, 1, uint32(settings - base)})
	putIFD(buf, settings,
		testEntry{tagOlympusPreviewStart, 1, uint32(jpegAt - base)},
		testEntry{tagOlympusPreviewLength, 1, uint32(len(jpegData))})
	copy(buf[jpegAt:], jpegData)
	return buf
}

const (
	olympusHeader = "OLYMPUS\x00II\x03\x00"
	omHeader      = "OM SYSTEM\x00\x00\x00II\x04\x00"
	oldHeader     = "OLYMP\x00\x01\x00"
)

func TestExtractPreview_VendorLayouts(t *testing.T) {
	jpegData := buildValidJPEG(t, 640, 480)
	tests := []struct {
		name, ext string
		data      []byte
	}{
		{"panasonic", ".rw2", buildRW2(tagPanasonicJpgFromRaw, jpegData)},
		{"panasonic newer tag", ".rw2", buildRW2(tagPanasonicJpgFromRaw2, jpegData)},
		{"olympus", ".orf", buildORF(olympusHeader, true, jpegData)},
		{"om system", ".orf", buildORF(omHeader, true, jpegData)},
		{"old olympus", ".orf", buildORF(oldHeader, false, jpegData)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test"+tt.ext)
			if err := os.WriteFile(path, tt.data, 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := ExtractPreview(path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !bytes.Equal(got, jpegData) {
				t.Fatalf("got %d bytes, want the %d-byte preview", len(got), len(jpegData))
			}
		})
	}
}

// Damaged files must end in an error, never a panic or an out-of-range read.
func TestExtractPreview_VendorLayoutsDamaged(t *testing.T) {
	jpegData := buildValidJPEG(t, 640, 480)
	full := map[string][]byte{
		".rw2": buildRW2(tagPanasonicJpgFromRaw, jpegData),
		".orf": buildORF(olympusHeader, true, jpegData),
	}

	for ext, data := range full {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test"+ext)
			// Cut the file inside every structure before the preview, and inside the preview.
			for size := 0; size < len(data); size += 7 {
				if err := os.WriteFile(path, data[:size], 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := extractTIFFPreview(path, nil); err == nil {
					t.Fatalf("expected an error for a file cut to %d bytes", size)
				}
			}
		})
	}
}

// The header bytes are written out literally: building them from the magic
// constant would accept a constant with its bytes swapped.
func TestExtractPreview_IIRSHeader(t *testing.T) {
	jpegData := buildValidJPEG(t, 640, 480)
	data := buildORF(olympusHeader, true, jpegData)
	copy(data, "IIRS")
	path := filepath.Join(t.TempDir(), "test.orf")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ExtractPreview(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, jpegData) {
		t.Fatalf("got %d bytes, want the %d-byte preview", len(got), len(jpegData))
	}
}

func TestExtractPreview_DamagedChainKeepsMakerPreview(t *testing.T) {
	jpegData := buildValidJPEG(t, 640, 480)
	data := buildRW2(tagPanasonicJpgFromRaw, jpegData)
	// IFD0 has one entry, so its next-IFD link follows at 8+2+12.
	binary.LittleEndian.PutUint32(data[22:], 0x7FFFFFFF)
	path := filepath.Join(t.TempDir(), "test.rw2")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ExtractPreview(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, jpegData) {
		t.Fatalf("got %d bytes, want the %d-byte preview", len(got), len(jpegData))
	}
}
