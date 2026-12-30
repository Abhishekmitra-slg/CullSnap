package image

import (
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// macOS converts HEIC photos with its own tool, which other systems don't have.
func TestGenerateThumbnail_HEIC_Upright(t *testing.T) {
	tc, err := NewThumbCache(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	thumbPath, err := tc.GenerateThumbnail(filepath.Join("..", "heic", "testdata", "orientation-6.heic"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(thumbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	size := img.Bounds().Size()
	if size.X >= size.Y {
		t.Fatalf("expected an upright thumbnail, got %v", size)
	}
	// The top is blue and red, from left to right.
	left, _, _, _ := img.At(20, 20).RGBA()
	right, _, _, _ := img.At(size.X-20, 20).RGBA()
	if left>>8 > 100 || right>>8 < 150 {
		t.Errorf("wrong rotation: red is %d on the left and %d on the right", left>>8, right>>8)
	}
}
