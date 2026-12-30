package raw

import (
	"path/filepath"
	"testing"
)

func TestSplitShotPath(t *testing.T) {
	tests := []struct{ path, stem, ext string }{
		{"IMG_1.CR3", "IMG_1", ".CR3"},
		{"IMG_1.xmp", "IMG_1", ".xmp"},
		{"IMG_1.CR3.xmp", "IMG_1", ".CR3.xmp"},
		{"IMG_1.jpg.XMP", "IMG_1", ".jpg.XMP"},
		{"IMG_1.HEIC.xmp", "IMG_1", ".HEIC.xmp"},
		{"IMG_1.MOV.xmp", "IMG_1", ".MOV.xmp"},
		{"clip.mp4.xmp", "clip", ".mp4.xmp"},
		{"2026.12.30.xmp", "2026.12.30", ".xmp"},
		{"IMG_1.CR3.jpg", "IMG_1.CR3", ".jpg"},
		{"README", "README", ""},
	}
	for _, tt := range tests {
		dir := filepath.Join("some", "dir.jpg")
		stem, ext := SplitShotPath(filepath.Join(dir, tt.path))
		if stem != filepath.Join(dir, tt.stem) || ext != tt.ext {
			t.Errorf("%s: got %q %q, want %q %q", tt.path, stem, ext, tt.stem, tt.ext)
		}
	}
	if ShotKeyOf("d/IMG_1.CR3.xmp") != ShotKeyOf("d/img_1.jpg") {
		t.Error("an edit file must share the key of its photo")
	}
}
