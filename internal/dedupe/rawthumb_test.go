package dedupe

import (
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// RAW thumbnails are cached under a versioned name, which duplicate detection
// must find, or it extracts every preview again.
func TestHashImageFromThumbnail_RAW(t *testing.T) {
	if logger.Log == nil {
		logger.Log = slog.New(slog.DiscardHandler)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.nef")
	if err := os.WriteFile(path, []byte("only the thumbnail can be read"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, cullImage.ThumbName(path, info.ModTime())))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 30, 20)), nil); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := hashImageFromThumbnail(path, dir); err != nil {
		t.Fatalf("cached RAW thumbnail was not used: %v", err)
	}
}
