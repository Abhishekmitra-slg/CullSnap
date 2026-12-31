package image

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"image"
	"os"
	"testing"
	"time"
)

func TestFaceSquare(t *testing.T) {
	photo := image.Rect(0, 0, 1600, 800)
	tests := []struct {
		name string
		box  image.Rectangle // in a copy 400 pixels wide
		want image.Rectangle
	}{
		{"in the middle", image.Rect(100, 90, 120, 110), image.Rect(380, 340, 500, 460)},
		{"higher than wide", image.Rect(105, 90, 115, 110), image.Rect(380, 340, 500, 460)},
		{"at the top left", image.Rect(0, 0, 20, 20), image.Rect(0, 0, 120, 120)},
		{"at the bottom right", image.Rect(380, 180, 400, 200), image.Rect(1480, 680, 1600, 800)},
		{"larger than the photo", image.Rect(0, 0, 400, 200), image.Rect(400, 0, 1200, 800)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := faceSquare(tt.box, 4, photo); got != tt.want {
				t.Errorf("faceSquare = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFacePicture(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	photo := writeJPEG(t, 800, 400, false) // red on the left, blue on the right
	date := time.Unix(1, 0)
	red, err := tc.FacePicture(t.Context(), photo, date, image.Rect(40, 40, 60, 60), 300)
	if err != nil {
		t.Fatal(err)
	}
	blue, err := tc.FacePicture(t.Context(), photo, date, image.Rect(240, 40, 260, 60), 300)
	if err != nil {
		t.Fatal(err)
	}
	for path, wantRed := range map[string]bool{red: true, blue: false} {
		img, err := openUpright(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Size(); got != image.Pt(facePictureSide, facePictureSide) {
			t.Errorf("size = %v", got)
		}
		if r, _, b, _ := img.At(80, 80).RGBA(); (r > b) != wantRed {
			t.Errorf("wrong part of the photo: red %d, blue %d", r, b)
		}
	}

	if err := os.Remove(photo); err != nil {
		t.Fatal(err)
	}
	if again, err := tc.FacePicture(t.Context(), photo, date, image.Rect(40, 40, 60, 60), 300); err != nil || again != red {
		t.Errorf("second request = %q, %v, want the stored picture", again, err)
	}
	if _, err := tc.FacePicture(t.Context(), photo, time.Unix(2, 0), image.Rect(40, 40, 60, 60), 300); err == nil {
		t.Error("a changed photo got the picture of the earlier one")
	}
	if _, err := tc.FacePicture(t.Context(), photo, date, image.Rectangle{}, 300); err == nil {
		t.Error("a face without a size was accepted")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	photo = writeJPEG(t, 800, 400, false)
	if _, err := tc.FacePicture(ctx, photo, date, image.Rect(40, 40, 60, 60), 300); !errors.Is(err, context.Canceled) {
		t.Errorf("error while the app closes = %v, want context.Canceled", err)
	}
}
