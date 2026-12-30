package image

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDecodeSmallerSharesMemory(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 100, 100)), nil); err != nil {
		t.Fatal(err)
	}
	const need = 100 * 100 * bytesPerPixel
	tests := []struct {
		name  string
		total int64
		want  int32 // photos decoded at the same time
	}{
		{"room for two", 2 * need, 2},
		{"room for one", need, 1},
		{"photo larger than the budget", need / 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := decodeBudget
			limit := newBudget(tt.total)
			decodeBudget = func() *budget { return limit }
			t.Cleanup(func() { decodeBudget = original })

			var running, most atomic.Int32
			var wg sync.WaitGroup
			for range 6 {
				wg.Go(func() {
					img, err := decodeSmaller(context.Background(), bytes.NewReader(photo.Bytes()), false, func(img image.Image) image.Image {
						now := running.Add(1)
						for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
						}
						time.Sleep(20 * time.Millisecond)
						running.Add(-1)
						return img
					})
					if err != nil || img == nil {
						t.Errorf("decodeSmaller = %v, %v", img, err)
					}
				})
			}
			wg.Wait()
			if most.Load() != tt.want {
				t.Errorf("%d photos were in memory at once, want %d", most.Load(), tt.want)
			}
		})
	}
}

func TestDecodeSmallerFreesMemoryAfterFailure(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 100, 100)), nil); err != nil {
		t.Fatal(err)
	}
	original := decodeBudget
	limit := newBudget(1)
	decodeBudget = func() *budget { return limit }
	t.Cleanup(func() { decodeBudget = original })

	cutOff := photo.Bytes()[:photo.Len()*3/4]
	if _, err := decodeSmaller(context.Background(), bytes.NewReader(cutOff), false, func(img image.Image) image.Image { return img }); err == nil {
		t.Fatal("the test needs a photo that fails to decode")
	}
	if !limit.free.TryAcquire(1) {
		t.Error("the memory of a photo that failed is never given back")
	}
}
