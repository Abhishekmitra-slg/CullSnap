package heic

import (
	"bytes"
	"testing"
)

func TestContainerExif(t *testing.T) {
	tests := []struct {
		name string
		item []byte
		want []byte
	}{
		{"structure right after the number", []byte("\x00\x00\x00\x00II*\x00"), []byte("II*\x00")},
		{"bytes to skip", []byte("\x00\x00\x00\x06Exif\x00\x00II*\x00"), []byte("II*\x00")},
		{"skip beyond the end", []byte("\xff\xff\xff\xffII*\x00"), nil},
		{"too short", []byte("\x00\x00"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &container{
				file:    tt.item,
				types:   map[uint32]string{7: "Exif"},
				extents: map[uint32][]extent{7: {{length: uint64(len(tt.item))}}},
			}
			if got := c.exif(); !bytes.Equal(got, tt.want) {
				t.Errorf("exif() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMetadata(t *testing.T) {
	for name, want := range map[string][2]int{"orientation-3.heic": {320, 192}, "orientation-5.heic": {192, 320}, "tiles.heic": {0, 0}} {
		width, height, _, err := Metadata("testdata/" + name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want[0] != 0 && (width != want[0] || height != want[1]) {
			t.Errorf("%s: %dx%d, want %dx%d", name, width, height, want[0], want[1])
		}
		if width <= 0 || height <= 0 {
			t.Errorf("%s: no size", name)
		}
	}
}
