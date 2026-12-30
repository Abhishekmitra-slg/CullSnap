package dedupe

import (
	"bytes"
	"cullsnap/internal/logger"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// An Exif block without any of the shown fields must not produce an empty card.
func TestExtractFullEXIF_NothingToShow(t *testing.T) {
	if logger.Log == nil {
		logger.Log = slog.New(slog.DiscardHandler)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	orientationOnly := []byte{
		0xFF, 0xE1, 0x00, 34, 'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0,
		1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0,
		0, 0, 0, 0,
	}
	data := append(append(append([]byte{}, buf.Bytes()[:2]...), orientationOnly...), buf.Bytes()[2:]...)

	path := filepath.Join(t.TempDir(), "turned.jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if info, err := ExtractFullEXIF(path); err == nil {
		t.Fatalf("expected an error, got %+v", info)
	}
}
