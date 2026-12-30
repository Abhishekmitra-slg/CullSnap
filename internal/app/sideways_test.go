package app

import (
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Face boxes found on a sideways preview must be neither shown nor kept.
func TestSidewaysAnalysisIsRedone(t *testing.T) {
	a := newVLMTestApp(t)
	a.pipeline = scoring.NewPipeline(scoring.NewRegistry())

	// A TIFF-based RAW whose only tag says it was held upright.
	data := make([]byte, 26)
	bo := binary.LittleEndian
	copy(data, "II")
	bo.PutUint16(data[2:], 42)
	bo.PutUint32(data[4:], 8)
	bo.PutUint16(data[8:], 1)
	bo.PutUint16(data[10:], 0x0112)
	bo.PutUint16(data[12:], 3)
	bo.PutUint32(data[14:], 1)
	bo.PutUint16(data[18:], 6)
	photo := filepath.Join(t.TempDir(), "portrait.nef")
	if err := os.WriteFile(photo, data, 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(photo, past, past); err != nil {
		t.Fatal(err)
	}

	save := func(provider string) {
		t.Helper()
		if err := a.store.SaveAIScore(&storage.AIScore{PhotoPath: photo, Provider: provider}); err != nil {
			t.Fatal(err)
		}
	}
	faces := []scoring.FaceRegion{{BoundingBox: image.Rect(10, 10, 60, 70)}}
	if err := a.saveFaces(photo, &scoring.CompositeScore{FaceCount: 1, Faces: faces}); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		provider string
		stale    bool
	}{
		{a.pipeline.Provider(), true},
		{a.pipeline.Provider() + uprightMark, false},
	} {
		save(tt.provider)
		if got := a.needsAnalysis(photo); got != tt.stale {
			t.Errorf("%q: needsAnalysis = %v, want %v", tt.provider, got, tt.stale)
		}
		result, err := a.GetPhotoAIScore(photo)
		if err != nil {
			t.Fatal(err)
		}
		if hidden := len(result.Detections) == 0; hidden != tt.stale {
			t.Errorf("%q: face boxes hidden = %v, want %v", tt.provider, hidden, tt.stale)
		}
	}
}
