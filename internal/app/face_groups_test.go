package app

import (
	"context"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// personVector returns the embedding of a face of one of several people.
func personVector(person int) []float32 {
	v := make([]float32, 8)
	v[person] = 1
	return v
}

func addScoredFace(t *testing.T, a *App, path string, score float64, person int) int64 {
	t.Helper()
	if err := a.store.SaveAIScore(&storage.AIScore{PhotoPath: path, OverallScore: score, FaceCount: 1}); err != nil {
		t.Fatal(err)
	}
	id, err := a.store.SaveFaceDetection(&storage.FaceDetection{
		PhotoPath: path, Embedding: float32SliceToBytes(personVector(person)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRunFaceClustering(t *testing.T) {
	a := newVLMTestApp(t)
	const folder = "/photos"
	addScoredFace(t, a, folder+"/1.jpg", 0.2, 0)
	addScoredFace(t, a, folder+"/2.jpg", 0.9, 0)
	addScoredFace(t, a, folder+"/3.jpg", 0.5, 0)
	addScoredFace(t, a, folder+"/3.jpg", 0.5, 1)
	addScoredFace(t, a, folder+"/4.jpg", 0.5, 1)
	addScoredFace(t, a, folder+"/5.jpg", 0.5, 2)

	if got := a.runFaceClustering(folder); got != 3 {
		t.Fatalf("got %d people, want 3", got)
	}
	people := func() map[string]storage.FaceCluster {
		t.Helper()
		results, err := a.GetAIResults(folder)
		if err != nil {
			t.Fatal(err)
		}
		byLabel := make(map[string]storage.FaceCluster)
		for _, c := range results.Clusters {
			byLabel[c.Label] = c
		}
		return byLabel
	}

	first := people()["Person 1"]
	if want := []string{folder + "/1.jpg", folder + "/2.jpg", folder + "/3.jpg"}; !slices.Equal(first.PhotoPaths, want) {
		t.Errorf("photos of the most frequent person = %v, want %v", first.PhotoPaths, want)
	}
	if first.PhotoCount != 3 || first.RepresentativePath != folder+"/2.jpg" {
		t.Errorf("got %d photos and representative %q, want 3 and the best photo", first.PhotoCount, first.RepresentativePath)
	}

	// What the user changed must survive another analysis with new photos.
	second, third := people()["Person 2"], people()["Person 3"]
	if err := a.RenameFaceCluster(int(first.ID), "Mia"); err != nil {
		t.Fatal(err)
	}
	if err := a.MergeFaceClusters(int(third.ID), int(second.ID)); err != nil {
		t.Fatal(err)
	}
	addScoredFace(t, a, folder+"/6.jpg", 0.5, 0)
	addScoredFace(t, a, folder+"/7.jpg", 0.5, 3)
	if got := a.runFaceClustering(folder); got != 3 {
		t.Fatalf("got %d people after the second run, want 3", got)
	}
	for label, want := range map[string]int{"Mia": 4, "Person 2": 3, "Person 1": 1} {
		if got := people()[label].PhotoCount; got != want {
			t.Errorf("%s has %d photos, want %d", label, got, want)
		}
	}

	if err := a.HideFaceCluster(int(people()["Mia"].ID), true); err != nil {
		t.Fatal(err)
	}
	a.runFaceClustering(folder)
	if _, visible := people()["Mia"]; visible {
		t.Error("a hidden person came back after another analysis")
	}
}

func TestNameFaceGroups_FreshNumbers(t *testing.T) {
	face := func(id int64) scoring.FaceClusterResult {
		return scoring.FaceClusterResult{Faces: []scoring.FaceEmbedding{{DetectionID: id}}}
	}
	previous := []storage.FaceCluster{{ID: 7, Label: "Person 1"}}
	groups := nameFaceGroups([]scoring.FaceClusterResult{face(10), face(11), face(12)}, previous, map[int64]int64{
		11: 7,
		12: 99, // an earlier group that no longer exists
	})
	var labels []string
	for _, g := range groups {
		labels = append(labels, g.label)
	}
	if want := "[Person 2 Person 1 Person 3]"; fmt.Sprint(labels) != want {
		t.Errorf("labels = %v, want %s", labels, want)
	}
}

// TestAnalyseAgainWithNewModels covers folders that were analysed before face
// recognition was available.
func TestAnalyseAgainWithNewModels(t *testing.T) {
	a := newVLMTestApp(t)
	registry := scoring.NewRegistry()
	recognition := &fakeModel{name: "recognizer"}
	registry.Register(recognition)
	a.pipeline = scoring.NewPipeline(registry)

	photo := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(photo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(photo, past, past); err != nil {
		t.Fatal(err)
	}
	analyse := func() {
		t.Helper()
		if err := a.store.SaveAIScore(&storage.AIScore{PhotoPath: photo, Provider: a.pipeline.Provider()}); err != nil {
			t.Fatal(err)
		}
	}

	if !a.needsAnalysis(photo) {
		t.Error("a new photo is skipped")
	}
	analyse()
	if a.needsAnalysis(photo) {
		t.Error("a photo is analysed twice with the same models")
	}
	recognition.available = true
	if !a.needsAnalysis(photo) {
		t.Error("a photo analysed without face recognition is skipped")
	}
	analyse() // finds no face that can be recognised
	if a.needsAnalysis(photo) {
		t.Error("a photo without a recognised face is analysed on every run")
	}
	if err := os.Chtimes(photo, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !a.needsAnalysis(photo) {
		t.Error("a changed photo is skipped")
	}
}

type fakeModel struct {
	name      string
	available bool
}

func (m *fakeModel) Name() string                     { return m.name }
func (m *fakeModel) Category() scoring.PluginCategory { return scoring.CategoryRecognition }
func (m *fakeModel) Models() []scoring.ModelSpec      { return []scoring.ModelSpec{{Name: m.name}} }
func (m *fakeModel) Available() bool                  { return m.available }
func (m *fakeModel) Init(string) error                { return nil }
func (m *fakeModel) Close() error                     { return nil }
func (m *fakeModel) Process(context.Context, image.Image) (scoring.PluginResult, error) {
	return scoring.PluginResult{}, nil
}

// TestSaveFaces_KeepsPeople verifies that names, merges and hidden people survive
// when all photos are analysed again and the boxes and embeddings are new.
func TestSaveFaces_KeepsPeople(t *testing.T) {
	a := newVLMTestApp(t)
	const folder = "/photos"
	left, right := image.Rect(20, 30, 80, 110), image.Rect(200, 40, 250, 110)
	analyse := func(shift image.Point, dimension int) {
		t.Helper()
		embedding := func(person int) []float32 {
			v := make([]float32, dimension)
			v[person] = 1
			return v
		}
		// Persons 0 and 1 on the left, 2 on the right.
		for i, people := range [][]int{{0, 2}, {0}, {1, 2}, {1}} {
			cs := &scoring.CompositeScore{}
			for _, person := range people {
				box := left
				if person == 2 {
					box = right
				}
				cs.Faces = append(cs.Faces, scoring.FaceRegion{BoundingBox: box.Add(shift)})
				cs.Embeddings = append(cs.Embeddings, embedding(person))
			}
			path := fmt.Sprintf("%s/%d.jpg", folder, i)
			a.saveFaces(path, cs)
			if err := a.store.SaveAIScore(&storage.AIScore{PhotoPath: path, FaceCount: len(people), SharpnessScore: 0.5}); err != nil {
				t.Fatal(err)
			}
		}
		a.runFaceClustering(folder)
	}
	visible := func() string {
		t.Helper()
		results, err := a.GetAIResults(folder)
		if err != nil {
			t.Fatal(err)
		}
		var people []string
		for _, c := range results.Clusters {
			people = append(people, fmt.Sprintf("%s: %d", c.Label, c.PhotoCount))
		}
		slices.Sort(people)
		return fmt.Sprint(people)
	}
	personIn := func(path string, box image.Rectangle) int {
		t.Helper()
		faces, err := a.store.GetFaceDetections(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, face := range faces {
			if face.BboxX == box.Min.X && face.ClusterID != nil {
				return int(*face.ClusterID)
			}
		}
		t.Fatalf("no person in %s at %v", path, box)
		return 0
	}

	analyse(image.Point{}, 8)
	if got, want := visible(), "[Person 1: 2 Person 2: 2 Person 3: 2]"; got != want {
		t.Fatalf("people = %s, want %s", got, want)
	}
	mia := personIn(folder+"/1.jpg", left)
	if err := a.RenameFaceCluster(mia, "Mia"); err != nil {
		t.Fatal(err)
	}
	if err := a.MergeFaceClusters(personIn(folder+"/3.jpg", left), mia); err != nil {
		t.Fatal(err)
	}
	if err := a.HideFaceCluster(personIn(folder+"/0.jpg", right), true); err != nil {
		t.Fatal(err)
	}

	analyse(image.Pt(5, -4), 16)
	if got, want := visible(), "[Mia: 4]"; got != want {
		t.Errorf("people after a new analysis = %s, want %s", got, want)
	}
}

func TestEarlierPerson(t *testing.T) {
	first, second := int64(1), int64(2)
	previous := []storage.FaceDetection{
		{ClusterID: &first, BboxX: 0, BboxY: 0, BboxW: 40, BboxH: 40},
		{ClusterID: &second, BboxX: 30, BboxY: 0, BboxW: 40, BboxH: 40},
		{BboxX: 200, BboxY: 0, BboxW: 40, BboxH: 40},
	}
	for name, tt := range map[string]struct {
		box  image.Rectangle
		want int64 // 0 for nobody
	}{
		"closest of two":            {image.Rect(27, 0, 67, 40), 2},
		"slightly different size":   {image.Rect(0, 0, 34, 44), 1},
		"touching only":             {image.Rect(0, 30, 40, 70), 0},
		"face that was in no group": {image.Rect(200, 0, 240, 40), 0},
		"empty box":                 {image.Rectangle{}, 0},
	} {
		got := earlierPerson(tt.box, previous)
		if (got == nil) != (tt.want == 0) || (got != nil && *got != tt.want) {
			t.Errorf("%s: got %v, want %d", name, got, tt.want)
		}
	}
}
