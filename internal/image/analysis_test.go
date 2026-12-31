package image

import (
	"bytes"
	"cullsnap/internal/logger"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/disintegration/imaging"
)

// writeJPEG saves a picture that is red on the left and blue on the right. With
// rotated set, the EXIF data says to turn it a quarter to the right.
func writeJPEG(t *testing.T, width, height int, rotated bool) string {
	t.Helper()
	img := imaging.New(width, height, color.NRGBA{B: 255, A: 255})
	img = imaging.Paste(img, imaging.New(width/2, height, color.NRGBA{R: 255, A: 255}), image.Point{})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if rotated {
		exif := []byte{
			0xFF, 0xE1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'M', 'M', 0, 42, 0, 0, 0, 8,
			0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0,
		}
		data = append(append(append([]byte{}, data[:2]...), exif...), data[2:]...)
	}
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadForAnalysis(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		width, height int
		rotated       bool
		want          image.Point
	}{
		{"small photo keeps its size", 400, 200, false, image.Pt(400, 200)},
		{"large photo is scaled down", 3200, 1600, false, image.Pt(1600, 800)},
		{"turned as in the viewer", 400, 200, true, image.Pt(200, 400)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img, err := tc.LoadForAnalysis(t.Context(), writeJPEG(t, tt.width, tt.height, tt.rotated))
			if err != nil {
				t.Fatal(err)
			}
			if got := img.Bounds().Size(); got != tt.want {
				t.Fatalf("size = %v, want %v", got, tt.want)
			}
			// Turned to the right, the left side of the picture is on top.
			r, _, b, _ := img.At(tt.want.X/4, tt.want.Y/4).RGBA()
			if r < b {
				t.Error("the top left corner is not red")
			}
			if tt.rotated {
				if r, _, b, _ := img.At(tt.want.X*3/4, tt.want.Y/4).RGBA(); r < b {
					t.Error("the picture was not turned")
				}
			}
		})
	}
}

func TestLoadForAnalysis_Unreadable(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "broken.jpg")
	if err := os.WriteFile(path, []byte("not a photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.LoadForAnalysis(t.Context(), path); err == nil {
		t.Error("got no error for a broken photo")
	}
}

func TestLoadForAnalysis_RejectsHugeClaimedSize(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	path := writeJPEG(t, 16, 16, true)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, claimJPEGSize(t, data, 20000, 20000), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.LoadForAnalysis(t.Context(), path); !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %v, want ErrTooLarge", err)
	}
}
