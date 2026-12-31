package raw

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// buildTrack builds a trak box whose only sample is size bytes at offset.
func buildTrack(offset, size int, wide bool) []byte {
	stsz := make([]byte, 16)
	binary.BigEndian.PutUint32(stsz[8:12], 1)
	binary.BigEndian.PutUint32(stsz[12:16], uint32(size))

	name, chunk := "stco", make([]byte, 12)
	binary.BigEndian.PutUint32(chunk[8:12], uint32(offset))
	if wide {
		name, chunk = "co64", make([]byte, 16)
		binary.BigEndian.PutUint64(chunk[8:16], uint64(offset))
	}
	binary.BigEndian.PutUint32(chunk[4:8], 1)

	stbl := buildBMFFBox("stbl", slices.Concat(buildBMFFBox("stsz", stsz), buildBMFFBox(name, chunk)))
	return buildBMFFBox("trak", buildBMFFBox("mdia", buildBMFFBox("minf", stbl)))
}

// buildCR3WithTracks puts a PRVW preview and one track per picture in a file.
func buildCR3WithTracks(preview []byte, wide bool, pictures ...[]byte) []byte {
	head := buildSyntheticCR3(preview)
	moovLen := 8
	for range pictures {
		moovLen += len(buildTrack(0, 0, wide))
	}
	offset := len(head) + moovLen + 8 // past the mdat header

	var tracks []byte
	for _, p := range pictures {
		tracks = append(tracks, buildTrack(offset, len(p), wide)...)
		offset += len(p)
	}
	return slices.Concat(head, buildBMFFBox("moov", tracks), buildBMFFBox("mdat", slices.Concat(pictures...)))
}

func TestExtractCR3Preview_PrefersFullSizeTrack(t *testing.T) {
	preview := buildValidJPEG(t, 160, 120)
	full := buildValidJPEG(t, 600, 400)
	smaller := buildValidJPEG(t, 320, 240)
	sensorData := bytes.Repeat([]byte{0x42}, 4096) // bigger than any JPEG, but not one

	for name, wide := range map[string]bool{"co64": true, "stco": false} {
		t.Run(name, func(t *testing.T) {
			path := writeCR3TempFile(t, "test.cr3", buildCR3WithTracks(preview, wide, smaller, full, sensorData))
			got, err := extractCR3Preview(path, true, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !bytes.Equal(got, full) {
				t.Fatalf("got %d bytes, want the %d-byte full-size JPEG", len(got), len(full))
			}
		})
	}
}

func TestExtractCR3Preview_DamagedTracksFallBack(t *testing.T) {
	preview := buildValidJPEG(t, 160, 120)
	data := buildCR3WithTracks(preview, true, buildValidJPEG(t, 600, 400))

	// Cutting into the full-size picture leaves the preview usable.
	path := writeCR3TempFile(t, "cut.cr3", data[:len(data)-10])
	got, err := extractCR3Preview(path, true, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, preview) {
		t.Fatalf("got %d bytes, want the %d-byte preview", len(got), len(preview))
	}
}

// Thumbnails and analysis take the screen-sized preview, which is much cheaper.
func TestExtractPreview_CR3SizeByUse(t *testing.T) {
	preview := buildValidJPEG(t, 160, 120)
	full := buildValidJPEG(t, 600, 400)
	path := writeCR3TempFile(t, "test.cr3", buildCR3WithTracks(preview, true, full))

	for name, tt := range map[string]struct {
		extract func(string) ([]byte, error)
		want    []byte
	}{
		"screen": {ExtractPreview, preview},
		"full":   {ExtractFullPreview, full},
	} {
		got, err := tt.extract(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(got, tt.want) {
			t.Errorf("%s: got %d bytes, want %d", name, len(got), len(tt.want))
		}
	}
}

// Only the first few tracks are looked at, so that a crafted file stays cheap.
func TestExtractCR3Preview_ManyTracks(t *testing.T) {
	preview := buildValidJPEG(t, 160, 120)
	pictures := make([][]byte, maxTracks+1)
	for i := range pictures {
		pictures[i] = []byte("not a picture")
	}
	pictures[maxTracks] = buildValidJPEG(t, 600, 400)
	path := writeCR3TempFile(t, "many.cr3", buildCR3WithTracks(preview, true, pictures...))

	got, err := ExtractFullPreview(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, preview) {
		t.Fatalf("got %d bytes, want the %d-byte preview", len(got), len(preview))
	}
}
