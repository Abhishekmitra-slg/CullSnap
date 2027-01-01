package app

import (
	"cullsnap/internal/analysis"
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
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: photo, Provider: provider}); err != nil {
			t.Fatal(err)
		}
	}
	faces := []scoring.FaceRegion{{BoundingBox: image.Rect(10, 10, 60, 70)}}
	if _, err := a.saveFaces(actor(a.store), photo, &scoring.CompositeScore{FaceCount: 1, Faces: faces}, false, false); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		provider string
		stale    bool
	}{
		{a.pipeline.Provider(), true},
		{a.pipeline.Provider() + analysis.UprightMark, false},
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

// A named person keeps their name although the upright boxes are elsewhere, and
// faces that cannot be matched yet are left until recognition is back.
func TestSidewaysReanalysisKeepsPeople(t *testing.T) {
	a := newVLMTestApp(t)
	folder := t.TempDir()
	photo := filepath.Join(folder, "portrait.jpg")

	found := func(box image.Rectangle, recognition bool) *scoring.CompositeScore {
		cs := &scoring.CompositeScore{
			FaceCount:   1,
			Faces:       []scoring.FaceRegion{{BoundingBox: box}},
			Recognition: recognition,
		}
		if recognition {
			cs.Embeddings = [][]float32{{1, 0}}
		}
		return cs
	}
	sidewaysBox, uprightBox := image.Rect(10, 200, 80, 260), image.Rect(200, 20, 260, 90)

	if _, err := a.saveFaces(actor(a.store), photo, found(sidewaysBox, true), false, false); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: photo, FaceCount: 1}); err != nil {
		t.Fatal(err)
	}
	a.analysis.ClusterFaces(actor(a.store), folder)
	people, err := a.store.GetFaceClusters(folder)
	if err != nil || len(people) != 1 {
		t.Fatalf("people = %v, error %v", people, err)
	}
	if err := a.RenameFaceCluster(int(people[0].ID), "Mia"); err != nil {
		t.Fatal(err)
	}

	kept, err := a.saveFaces(actor(a.store), photo, found(uprightBox, false), false, true)
	if err != nil || !kept {
		t.Fatalf("without recognition: kept = %v, error %v", kept, err)
	}
	if kept, err = a.saveFaces(actor(a.store), photo, found(uprightBox, true), false, true); err != nil || kept {
		t.Fatalf("with recognition: kept = %v, error %v", kept, err)
	}
	a.analysis.ClusterFaces(actor(a.store), folder)

	people, err = a.store.GetFaceClusters(folder)
	if err != nil || len(people) != 1 || people[0].Label != "Mia" {
		t.Errorf("people = %+v, error %v, want Mia", people, err)
	}
	faces, err := a.store.GetFaceDetections(photo)
	if err != nil || len(faces) != 1 || faces[0].BboxX != uprightBox.Min.X {
		t.Errorf("faces = %+v, error %v, want the upright box", faces, err)
	}
}
