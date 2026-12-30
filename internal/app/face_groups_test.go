package app

import (
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"fmt"
	"slices"
	"testing"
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
