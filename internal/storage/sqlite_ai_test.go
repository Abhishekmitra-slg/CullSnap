package storage

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

func TestSaveAndGetAIScore(t *testing.T) {
	store := newTestStore(t)

	err := store.SaveAIScore(actor(store), &AIScore{PhotoPath: "/photos/test.jpg", OverallScore: 0.87, FaceCount: 2, Provider: "Local ONNX"})
	if err != nil {
		t.Fatalf("SaveAIScore failed: %v", err)
	}

	score, err := store.GetAIScore("/photos/test.jpg")
	if err != nil {
		t.Fatalf("GetAIScore failed: %v", err)
	}
	if score == nil {
		t.Fatal("GetAIScore returned nil")
	}
	if score.OverallScore != 0.87 {
		t.Errorf("OverallScore = %f, want 0.87", score.OverallScore)
	}
	if score.FaceCount != 2 {
		t.Errorf("FaceCount = %d, want 2", score.FaceCount)
	}
	if score.Provider != "Local ONNX" {
		t.Errorf("Provider = %s, want Local ONNX", score.Provider)
	}
}

func TestGetAIScore_NotFound(t *testing.T) {
	store := newTestStore(t)

	score, err := store.GetAIScore("/nonexistent.jpg")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if score != nil {
		t.Error("expected nil for nonexistent path")
	}
}

func TestGetAIScoresForFolder(t *testing.T) {
	store := newTestStore(t)

	_ = store.SaveAIScore(actor(store), &AIScore{PhotoPath: "/photos/a.jpg", OverallScore: 0.9, FaceCount: 1, Provider: "Local ONNX"})
	_ = store.SaveAIScore(actor(store), &AIScore{PhotoPath: "/photos/b.jpg", OverallScore: 0.7, FaceCount: 0, Provider: "Local ONNX"})
	_ = store.SaveAIScore(actor(store), &AIScore{PhotoPath: "/other/c.jpg", OverallScore: 0.5, FaceCount: 1, Provider: "Cloud"})

	scores, err := store.GetAIScoresForFolder("/photos")
	if err != nil {
		t.Fatalf("GetAIScoresForFolder failed: %v", err)
	}
	if len(scores) != 2 {
		t.Errorf("got %d scores, want 2", len(scores))
	}
}

func TestSaveAndGetFaceDetection(t *testing.T) {
	store := newTestStore(t)

	det := &FaceDetection{
		PhotoPath:    "/photos/test.jpg",
		BboxX:        10,
		BboxY:        20,
		BboxW:        100,
		BboxH:        120,
		EyeSharpness: 0.92,
		Expression:   0.78,
		Confidence:   0.95,
		Embedding:    []byte{1, 2, 3, 4},
	}

	id, err := store.SaveFaceDetection(actor(store), det)
	if err != nil {
		t.Fatalf("SaveFaceDetection failed: %v", err)
	}
	if id == 0 {
		t.Error("expected non-zero ID")
	}

	dets, err := store.GetFaceDetections("/photos/test.jpg")
	if err != nil {
		t.Fatalf("GetFaceDetections failed: %v", err)
	}
	if len(dets) != 1 {
		t.Fatalf("got %d detections, want 1", len(dets))
	}
	if dets[0].EyeSharpness != 0.92 {
		t.Errorf("EyeSharpness = %f, want 0.92", dets[0].EyeSharpness)
	}
}

func TestSaveAndGetFaceCluster(t *testing.T) {
	store := newTestStore(t)

	cluster := &FaceCluster{
		FolderPath:         "/photos",
		Label:              "Person 1",
		RepresentativePath: "/photos/test.jpg",
		PhotoCount:         5,
	}

	id, err := store.SaveFaceCluster(actor(store), cluster)
	if err != nil {
		t.Fatalf("SaveFaceCluster failed: %v", err)
	}
	if id == 0 {
		t.Error("expected non-zero ID")
	}

	clusters, err := store.GetFaceClusters("/photos")
	if err != nil {
		t.Fatalf("GetFaceClusters failed: %v", err)
	}
	if len(clusters) != 1 {
		t.Fatalf("got %d clusters, want 1", len(clusters))
	}
	if clusters[0].Label != "Person 1" {
		t.Errorf("Label = %s, want Person 1", clusters[0].Label)
	}
}

func TestRenameFaceCluster(t *testing.T) {
	store := newTestStore(t)

	id, _ := store.SaveFaceCluster(actor(store), &FaceCluster{
		FolderPath: "/photos", Label: "Person 1", PhotoCount: 3,
	})

	err := store.RenameFaceCluster(actor(store), id, "Sarah")
	if err != nil {
		t.Fatalf("RenameFaceCluster failed: %v", err)
	}

	clusters, _ := store.GetFaceClusters("/photos")
	if clusters[0].Label != "Sarah" {
		t.Errorf("Label = %s, want Sarah", clusters[0].Label)
	}
}

func TestMergeFaceClusters(t *testing.T) {
	store := newTestStore(t)

	id1, _ := store.SaveFaceCluster(actor(store), &FaceCluster{
		FolderPath: "/photos", Label: "Person 1", PhotoCount: 3,
	})
	id2, _ := store.SaveFaceCluster(actor(store), &FaceCluster{
		FolderPath: "/photos", Label: "Person 2", PhotoCount: 2,
	})

	// Add detections to both clusters
	_, _ = store.SaveFaceDetection(actor(store), &FaceDetection{
		PhotoPath: "/photos/a.jpg", ClusterID: &id1,
		BboxX: 10, BboxY: 10, BboxW: 50, BboxH: 50, Confidence: 0.9,
	})
	_, _ = store.SaveFaceDetection(actor(store), &FaceDetection{
		PhotoPath: "/photos/b.jpg", ClusterID: &id2,
		BboxX: 20, BboxY: 20, BboxW: 60, BboxH: 60, Confidence: 0.9,
	})

	err := store.MergeFaceClusters(actor(store), id2, id1) // merge id2 INTO id1
	if err != nil {
		t.Fatalf("MergeFaceClusters failed: %v", err)
	}

	clusters, _ := store.GetFaceClusters("/photos")
	if len(clusters) != 1 {
		t.Fatalf("got %d clusters after merge, want 1", len(clusters))
	}
	if clusters[0].PhotoCount != 5 {
		t.Errorf("merged PhotoCount = %d, want 5", clusters[0].PhotoCount)
	}

	// Check detections were reassigned
	dets, _ := store.GetFaceDetections("/photos/b.jpg")
	if len(dets) != 1 || *dets[0].ClusterID != id1 {
		t.Error("detection not reassigned to target cluster")
	}
}

// TestPeopleSurviveRestart verifies that a merge into a named person and a hidden
// person are still there after the app was closed.
func TestPeopleSurviveRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	store := newStoreAt(t, dbPath)
	people := make([]int64, 3)
	for i := range people {
		id, err := store.SaveFaceCluster(actor(store), &FaceCluster{FolderPath: "/photos", Label: fmt.Sprintf("Person %d", i+1), PhotoCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: fmt.Sprintf("/photos/%d.jpg", i), ClusterID: &id}); err != nil {
			t.Fatal(err)
		}
		people[i] = id
	}
	err := errors.Join(
		store.RenameFaceCluster(actor(store), people[0], "Mae"),
		store.MergeFaceClusters(actor(store), people[1], people[0]),
		store.HideFaceCluster(actor(store), people[2], true),
		store.Close(),
	)
	if err != nil {
		t.Fatal(err)
	}

	store = newStoreAt(t, dbPath)
	clusters, err := store.GetAllFaceClusters("/photos")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range clusters {
		got = append(got, fmt.Sprintf("%s %d hidden=%t", c.Label, c.PhotoCount, c.Hidden))
	}
	slices.Sort(got)
	if want := []string{"Mae 2 hidden=false", "Person 3 1 hidden=true"}; !slices.Equal(got, want) {
		t.Errorf("people after a restart = %v, want %v", got, want)
	}
	faces, err := store.GetFaceDetections("/photos/1.jpg")
	if err != nil || len(faces) != 1 || faces[0].ClusterID == nil || *faces[0].ClusterID != people[0] {
		t.Errorf("face of the merged person = %+v, %v, want it to belong to Mae", faces, err)
	}
}

func TestHideFaceCluster(t *testing.T) {
	store := newTestStore(t)

	id, _ := store.SaveFaceCluster(actor(store), &FaceCluster{
		FolderPath: "/photos", Label: "Person 1", PhotoCount: 1,
	})

	err := store.HideFaceCluster(actor(store), id, true)
	if err != nil {
		t.Fatalf("HideFaceCluster failed: %v", err)
	}

	clusters, _ := store.GetFaceClusters("/photos")
	if len(clusters) != 0 {
		t.Error("hidden cluster should not appear in GetFaceClusters")
	}

	all, _ := store.GetAllFaceClusters("/photos")
	if len(all) != 1 {
		t.Error("hidden cluster should appear in GetAllFaceClusters")
	}
}

// newTestStore creates a temporary in-memory store for testing.
// Reuse the pattern from existing tests.
func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("failed to create test store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// TestMergeFaceClusters_InvalidTarget verifies that a merge that cannot work
// leaves the faces with the person they belong to.
func TestMergeFaceClusters_InvalidTarget(t *testing.T) {
	store := newTestStore(t)
	add := func(folder string) int64 {
		t.Helper()
		id, err := store.SaveFaceCluster(actor(store), &FaceCluster{FolderPath: folder, Label: "Person", PhotoCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	source, target, elsewhere := add("/photos"), add("/photos"), add("/other")
	if _, err := store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: "/photos/a.jpg", ClusterID: &source}); err != nil {
		t.Fatal(err)
	}

	for name, invalid := range map[string]int64{
		"deleted person": 9999, "same person": source, "other folder": elsewhere,
	} {
		if err := store.MergeFaceClusters(actor(store), source, invalid); err == nil {
			t.Errorf("%s: got no error", name)
		}
		faces, err := store.GetFaceDetectionsForCluster(source)
		if err != nil {
			t.Fatal(err)
		}
		if len(faces) != 1 {
			t.Fatalf("%s: the person has %d faces left, want 1", name, len(faces))
		}
	}
	if err := store.MergeFaceClusters(actor(store), 9999, target); err == nil {
		t.Error("deleted source: got no error")
	}

	if err := store.MergeFaceClusters(actor(store), source, target); err != nil {
		t.Fatalf("valid merge: %v", err)
	}
	photos, err := store.GetFaceClusterPhotos("/photos")
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 1 || len(photos[target]) != 1 {
		t.Errorf("photos after the merge = %v, want one for person %d", photos, target)
	}
}

// TestAIScoreIncludesDescription verifies that scores are read together with what
// the photo description model said, whichever folder was analysed.
func TestAIScoreIncludesDescription(t *testing.T) {
	store := newTestStore(t)
	for _, path := range []string{"/photos/sub/a.jpg", "/photos/sub/b.jpg"} {
		if err := store.SaveAIScore(actor(store), &AIScore{PhotoPath: path, OverallScore: 0.5, SharpnessScore: 0.9}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath: "/photos/sub/a.jpg", FolderPath: "/photos", Aesthetic: 0.7, Composition: 0.6,
	}); err != nil {
		t.Fatal(err)
	}

	scores, err := store.GetAIScoresForFolder("/photos/sub")
	if err != nil {
		t.Fatal(err)
	}
	if len(scores) != 2 {
		t.Fatalf("got %d scores, want 2", len(scores))
	}
	for _, fromFolder := range scores {
		single, err := store.GetAIScore(fromFolder.PhotoPath)
		if err != nil {
			t.Fatal(err)
		}
		var aesthetic, composition float64
		if fromFolder.PhotoPath == "/photos/sub/a.jpg" {
			aesthetic, composition = 0.7, 0.6
		}
		for _, got := range []AIScore{fromFolder, *single} {
			if got.AestheticScore != aesthetic || got.CompositionScore != composition || got.SharpnessScore != 0.9 {
				t.Errorf("%s: got aesthetic %v, composition %v, sharpness %v", got.PhotoPath,
					got.AestheticScore, got.CompositionScore, got.SharpnessScore)
			}
		}
	}
}

func TestReplaceFaceDetections(t *testing.T) {
	store := newTestStore(t)
	const photo = "/photos/a.jpg"
	replace := func(widths ...int) error {
		var faces []FaceDetection
		for _, width := range widths {
			faces = append(faces, FaceDetection{PhotoPath: photo, BboxW: width})
		}
		return store.ReplaceFaceDetections(actor(store), photo, faces, 0)
	}
	check := func(want ...int) {
		t.Helper()
		faces, err := store.GetFaceDetections(photo)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, face := range faces {
			got = append(got, face.BboxW)
		}
		if !slices.Equal(got, want) {
			t.Errorf("faces = %v, want %v", got, want)
		}
	}

	if err := replace(1, 2); err != nil {
		t.Fatal(err)
	}
	check(1, 2)
	if err := replace(3); err != nil {
		t.Fatal(err)
	}
	check(3)

	if _, err := store.db.Exec(`CREATE TRIGGER fail BEFORE INSERT ON face_detections WHEN NEW.bbox_w = 5
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if err := replace(4, 5); err == nil {
		t.Error("no error from a failed insert")
	}
	check(3)
}

// TestReplaceFaceClusters_Failure verifies that a failure leaves the earlier people,
// who carry the names that the user gave.
func TestReplaceFaceClusters_Failure(t *testing.T) {
	store := newTestStore(t)
	const folder = "/photos"
	face, err := store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: folder + "/a.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	person := func(label string) PersonFaces {
		return PersonFaces{FaceCluster: FaceCluster{Label: label, Hidden: true}, DetectionIDs: []int64{face}}
	}
	if err := store.ReplaceFaceClusters(actor(store), folder, []PersonFaces{person("Mia")}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER fail BEFORE INSERT ON face_clusters WHEN NEW.label = 'Bad'
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceFaceClusters(actor(store), folder, []PersonFaces{person("Noah"), person("Bad")}); err == nil {
		t.Error("no error from a failed insert")
	}
	people, err := store.GetAllFaceClusters(folder)
	if err != nil || len(people) != 1 || people[0].Label != "Mia" || !people[0].Hidden {
		t.Fatalf("people = %+v, error %v, want only Mia, hidden", people, err)
	}
	faces, err := store.GetFaceDetectionsForCluster(people[0].ID)
	if err != nil || len(faces) != 1 {
		t.Errorf("faces of Mia = %v, error %v", faces, err)
	}
}
