package app

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/disintegration/imaging"
)

// personVector returns the embedding of a face of one of several people.
func personVector(person int) []float32 {
	v := make([]float32, 8)
	v[person] = 1
	return v
}

func addScoredFace(t *testing.T, a *App, path string, score float64, person int) int64 {
	t.Helper()
	if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path, OverallScore: score, FaceCount: 1}); err != nil {
		t.Fatal(err)
	}
	id, err := a.store.SaveFaceDetection(actor(a.store), &storage.FaceDetection{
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

	if got := a.runFaceClustering(actor(a.store), folder); got != 3 {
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
	if got := a.runFaceClustering(actor(a.store), folder); got != 3 {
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
	a.runFaceClustering(actor(a.store), folder)
	if _, visible := people()["Mia"]; visible {
		t.Error("a hidden person came back after another analysis")
	}

	results, err := a.GetAIResults(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(results.HiddenClusters) != 1 || results.HiddenClusters[0].Label != "Mia" || results.HiddenClusters[0].PhotoCount != 4 {
		t.Fatalf("hidden people = %+v, want Mia with 4 photos", results.HiddenClusters)
	}
	if err := a.HideFaceCluster(int(results.HiddenClusters[0].ID), false); err != nil {
		t.Fatal(err)
	}
	if _, visible := people()["Mia"]; !visible {
		t.Error("a hidden person cannot be shown again")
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
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: photo, Provider: a.pipeline.Provider()}); err != nil {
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

// failingModel finds one face, or recognises it, until fail is set.
type failingModel struct {
	fakeModel
	category scoring.PluginCategory
	fail     func() error
	look     []float32 // of the face, if not the usual one
}

func (m *failingModel) Category() scoring.PluginCategory { return m.category }

func (m *failingModel) Process(context.Context, image.Image) (scoring.PluginResult, error) {
	if m.fail != nil {
		return scoring.PluginResult{}, m.fail()
	}
	return scoring.PluginResult{Faces: []scoring.FaceRegion{{BoundingBox: image.Rect(10, 10, 60, 70)}}}, nil
}

func (m *failingModel) ProcessRegions(context.Context, image.Image, []scoring.FaceRegion) (scoring.PluginResult, error) {
	if m.fail != nil {
		return scoring.PluginResult{}, m.fail()
	}
	look := m.look
	if look == nil {
		look = []float32{1, 0}
	}
	return scoring.PluginResult{Embeddings: []scoring.FaceEmbedding{{Embedding: look}}}, nil
}

// TestFailedAnalysisKeepsPeople verifies that a photo stays as it was, and is tried
// again, when finding or recognising faces fails or the user cancels.
func TestFailedAnalysisKeepsPeople(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	broken := func() error { return errors.New("out of memory") }
	cancelled := func() error { cancel(); return ctx.Err() }

	for name, tt := range map[string]struct {
		detect, recognise func() error
	}{
		"detection fails":             {detect: broken},
		"recognition fails":           {recognise: broken},
		"cancelled while recognising": {recognise: cancelled},
	} {
		t.Run(name, func(t *testing.T) {
			a := newVLMTestApp(t)
			detector := &failingModel{fakeModel: fakeModel{name: "old detector", available: true}, category: scoring.CategoryDetection}
			recogniser := &failingModel{fakeModel: fakeModel{name: "recognizer", available: true}, category: scoring.CategoryRecognition}
			registry := scoring.NewRegistry()
			registry.Register(detector)
			registry.Register(recogniser)
			a.pipeline = scoring.NewPipeline(registry)

			folder := t.TempDir()
			photo := filepath.Join(folder, "photo.png")
			if err := imaging.Save(image.NewGray(image.Rect(0, 0, 300, 200)), photo); err != nil {
				t.Fatal(err)
			}
			if _, err := a.analysePhoto(t.Context(), actor(a.store), photo); err != nil {
				t.Fatal(err)
			}
			a.runFaceClustering(actor(a.store), folder)
			people, err := a.store.GetFaceClusters(folder)
			if err != nil || len(people) != 1 {
				t.Fatalf("people = %v, error %v", people, err)
			}
			if err := a.RenameFaceCluster(int(people[0].ID), "Mia"); err != nil {
				t.Fatal(err)
			}

			detector.name = "new detector"
			detector.fail, recogniser.fail = tt.detect, tt.recognise
			if _, err := a.analysePhoto(ctx, actor(a.store), photo); err == nil {
				t.Error("no error from a failed analysis")
			}
			if !a.needsAnalysis(photo) {
				t.Error("a photo counts as analysed after a failure")
			}
			a.runFaceClustering(actor(a.store), folder)
			people, err = a.store.GetFaceClusters(folder)
			if err != nil || len(people) != 1 || people[0].Label != "Mia" {
				t.Errorf("people after a failure = %+v, error %v, want Mia", people, err)
			}
		})
	}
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
			cs := &scoring.CompositeScore{Recognition: true}
			for _, person := range people {
				box := left
				if person == 2 {
					box = right
				}
				cs.Faces = append(cs.Faces, scoring.FaceRegion{BoundingBox: box.Add(shift)})
				cs.Embeddings = append(cs.Embeddings, embedding(person))
			}
			path := fmt.Sprintf("%s/%d.jpg", folder, i)
			if _, err := a.saveFaces(actor(a.store), path, cs, false, false); err != nil {
				t.Fatal(err)
			}
			if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path, FaceCount: len(people), SharpnessScore: 0.5}); err != nil {
				t.Fatal(err)
			}
		}
		a.runFaceClustering(actor(a.store), folder)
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

	// Without the recognition model, new faces could not be grouped.
	for i := range 4 {
		cs := &scoring.CompositeScore{Faces: []scoring.FaceRegion{{BoundingBox: right}}}
		if _, err := a.saveFaces(actor(a.store), fmt.Sprintf("%s/%d.jpg", folder, i), cs, false, false); err != nil {
			t.Fatal(err)
		}
	}
	a.runFaceClustering(actor(a.store), folder)
	if got, want := visible(), "[Mia: 4]"; got != want {
		t.Errorf("people after an analysis without face recognition = %s, want %s", got, want)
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

// TestRankingsFollowPeople verifies that a person is ranked under their current
// name only, and that a ranking goes once it is about other photos.
func TestRankingsFollowPeople(t *testing.T) {
	a := newVLMTestApp(t)
	const folder = "/photos"
	photo := func(i int) string { return fmt.Sprintf("%s/%d.jpg", folder, i) }
	add := func(i, person int) {
		t.Helper()
		embedding := make([]float32, 8)
		embedding[person] = 1
		if _, err := a.saveFaces(actor(a.store), photo(i), &scoring.CompositeScore{
			Faces:       []scoring.FaceRegion{{BoundingBox: image.Rect(20, 30, 80, 110)}},
			Embeddings:  [][]float32{embedding},
			Recognition: true,
		}, false, false); err != nil {
			t.Fatal(err)
		}
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: photo(i), FaceCount: 1}); err != nil {
			t.Fatal(err)
		}
	}
	rank := func(label string, photos ...int) {
		t.Helper()
		group := storage.VLMRankingGroupRow{FolderPath: folder, GroupLabel: label, PhotoCount: len(photos)}
		for i, p := range photos {
			group.Rankings = append(group.Rankings, storage.VLMRankingRow{PhotoPath: photo(p), Rank: i + 1})
		}
		if err := a.store.SaveVLMRanking(actor(a.store), group); err != nil {
			t.Fatal(err)
		}
	}
	id := func(label string) int {
		t.Helper()
		people, err := a.store.GetAllFaceClusters(folder)
		if err != nil {
			t.Fatal(err)
		}
		for _, person := range people {
			if person.Label == label {
				return int(person.ID)
			}
		}
		t.Fatalf("no person called %s", label)
		return 0
	}
	check := func(when, want string) {
		t.Helper()
		rankings, err := a.GetVLMRankingsForFolder(folder)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range rankings {
			got = append(got, fmt.Sprintf("%s: %d", r.GroupLabel, len(r.Rankings)))
		}
		if fmt.Sprint(got) != want {
			t.Errorf("rankings %s = %v, want %s", when, got, want)
		}
	}
	analyse := func(wantRemoved int) {
		t.Helper()
		a.runFaceClustering(actor(a.store), folder)
		if removed := a.removeOutdatedRankings(actor(a.store), folder); removed != wantRemoved {
			t.Errorf("removed %d outdated rankings, want %d", removed, wantRemoved)
		}
	}

	for i, person := range []int{0, 0, 1, 1} {
		add(i, person)
	}
	analyse(0)
	rank("Person 1", 0, 1)
	rank("Person 2", 2, 3)
	rank("Somebody", 0, 1) // left behind by an earlier version
	check("after the first analysis", "[Person 1: 2 Person 2: 2]")

	if err := a.RenameFaceCluster(id("Person 1"), "Somebody"); err != nil {
		t.Fatal(err)
	}
	check("after a rename", "[Person 2: 2 Somebody: 2]")
	analyse(0)
	check("after a rename and an analysis", "[Person 2: 2 Somebody: 2]")

	if err := a.HideFaceCluster(id("Somebody"), true); err != nil {
		t.Fatal(err)
	}
	check("after hiding", "[Person 2: 2]")
	analyse(0)
	if err := a.HideFaceCluster(id("Somebody"), false); err != nil {
		t.Fatal(err)
	}
	check("after showing again", "[Person 2: 2 Somebody: 2]")

	if err := a.MergeFaceClusters(id("Person 2"), id("Somebody")); err != nil {
		t.Fatal(err)
	}
	check("after a merge", "[Somebody: 2]")
	analyse(2)
	check("after a merge and an analysis", "[]")

	rank("Somebody", 3, 2, 1, 0)
	rank("Somebody", 3, 2, 1) // the model may leave one out
	check("after ranking twice", "[Somebody: 3]")
	add(4, 0)
	analyse(1)
}

// TestClearAIData verifies that analysing from scratch processes every photo again
// and keeps the people, also those in a photo that fails, unless the user asks to
// forget them. Photos that were deleted no longer count.
func TestClearAIData(t *testing.T) {
	for name, tt := range map[string]struct {
		forget, fail, remove bool
		want                 string
	}{
		"keep people":              {want: "[Mia: 2]"},
		"keep people when failing": {fail: true, want: "[Mia: 2]"},
		"photo was deleted":        {remove: true, want: "[Mia: 1]"},
		"forget people":            {forget: true, want: "[Person 1: 2]"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newVLMTestApp(t)
			detector := &failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection}
			registry := scoring.NewRegistry()
			registry.Register(detector)
			registry.Register(&failingModel{fakeModel: fakeModel{name: "recognizer", available: true}, category: scoring.CategoryRecognition})
			a.pipeline = scoring.NewPipeline(registry)

			folder := t.TempDir()
			photos := []string{filepath.Join(folder, "0.png"), filepath.Join(folder, "1.png")}
			for _, photo := range photos {
				if err := imaging.Save(image.NewGray(image.Rect(0, 0, 300, 200)), photo); err != nil {
					t.Fatal(err)
				}
				if _, err := a.analysePhoto(t.Context(), actor(a.store), photo); err != nil {
					t.Fatal(err)
				}
			}
			a.runFaceClustering(actor(a.store), folder)
			people, err := a.store.GetFaceClusters(folder)
			if err != nil || len(people) != 1 {
				t.Fatalf("people = %v, error %v", people, err)
			}
			if err := a.RenameFaceCluster(int(people[0].ID), "Mia"); err != nil {
				t.Fatal(err)
			}
			if err := a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{PhotoPath: photos[0], FolderPath: folder, Backend: "llamacpp"}); err != nil {
				t.Fatal(err)
			}

			if tt.remove {
				if err := os.Remove(photos[1]); err != nil {
					t.Fatal(err)
				}
				photos = photos[:1]
			}
			cache, err := cullImage.NewThumbCache(t.TempDir(), false)
			if err != nil {
				t.Fatal(err)
			}
			a.thumbCache = cache
			picture := filepath.Join(cache.CacheDir(), "face-ab.jpg")
			if err := os.WriteFile(picture, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := a.ClearAIData(folder, tt.forget); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(picture); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("picture of a face after clearing: %v", err)
			}
			if score, err := a.store.GetVLMScore(photos[0]); err != nil || score != nil {
				t.Errorf("description after clearing = %v, error %v", score, err)
			}
			if tt.fail {
				detector.fail = func() error { return errors.New("out of memory") }
			}
			for _, photo := range photos {
				if !a.needsAnalysis(photo) {
					t.Errorf("%s is not analysed again", photo)
				}
				if _, err := a.analysePhoto(t.Context(), actor(a.store), photo); (err != nil) != tt.fail {
					t.Fatal(err)
				}
			}
			a.runFaceClustering(actor(a.store), folder)

			people, err = a.store.GetFaceClusters(folder)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, person := range people {
				got = append(got, fmt.Sprintf("%s: %d", person.Label, person.PhotoCount))
			}
			if fmt.Sprint(got) != tt.want {
				t.Errorf("people = %v, want %s", got, tt.want)
			}
		})
	}

	// A drive that is not connected leaves no folder behind, or an empty one.
	for name, folder := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "unplugged"),
		"empty":   t.TempDir(),
	} {
		for _, forget := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s folder, forget %v", name, forget), func(t *testing.T) {
				a := newVLMTestApp(t)
				photo := filepath.Join(folder, "1.jpg")
				addScoredFace(t, a, photo, 0.5, 0)
				a.runFaceClustering(actor(a.store), folder)
				if err := a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{PhotoPath: photo, FolderPath: folder}); err != nil {
					t.Fatal(err)
				}
				group := storage.VLMRankingGroupRow{FolderPath: folder, GroupLabel: "Person 1", PhotoCount: 1}
				if err := a.store.SaveVLMRanking(actor(a.store), group); err != nil {
					t.Fatal(err)
				}

				if err := a.ClearAIData(folder, forget); err == nil {
					t.Error("no error for a folder without photos")
				}

				description, err := a.store.GetVLMScore(photo)
				if err != nil || description == nil {
					t.Errorf("description = %v, error %v, want it kept", description, err)
				}
				rankings, err := a.store.GetVLMRankingsForFolder(folder)
				if err != nil || len(rankings) != 1 {
					t.Errorf("rankings = %v, error %v, want one", rankings, err)
				}
				people, err := a.store.GetFaceClusters(folder)
				if err != nil || len(people) != 1 {
					t.Errorf("people = %v, error %v, want one", people, err)
				}
				if score, err := a.store.GetAIScore(photo); err != nil || score == nil {
					t.Errorf("score = %v, error %v, want it kept", score, err)
				}
			})
		}
	}
}

// TestPeopleInReplacedPhoto verifies that a changed photo keeps the name of a person
// who is still in it, and does not give that name to someone else at the same place.
func TestPeopleInReplacedPhoto(t *testing.T) {
	for name, tt := range map[string]struct {
		look          []float32
		noRecognition bool
		want          string
	}{
		"edited photo of the same person": {look: []float32{0.9, 0.1}, want: "[Mia: 2]"},
		"photo of someone else":           {look: []float32{0, 1}, want: "[Mia: 1 Person 1: 1]"},
		"faces can't be recognised":       {noRecognition: true, want: "[Mia: 1]"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newVLMTestApp(t)
			recognizer := &failingModel{fakeModel: fakeModel{name: "recognizer", available: true}, category: scoring.CategoryRecognition}
			registry := scoring.NewRegistry()
			registry.Register(&failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection})
			registry.Register(recognizer)
			a.pipeline = scoring.NewPipeline(registry)

			folder := t.TempDir()
			photos := []string{filepath.Join(folder, "0.png"), filepath.Join(folder, "1.png")}
			analyse := func(photo string, width int) {
				t.Helper()
				if err := imaging.Save(image.NewGray(image.Rect(0, 0, width, 80)), photo); err != nil {
					t.Fatal(err)
				}
				if _, err := a.analysePhoto(t.Context(), actor(a.store), photo); err != nil {
					t.Fatal(err)
				}
			}
			for _, photo := range photos {
				analyse(photo, 100)
			}
			a.runFaceClustering(actor(a.store), folder)
			people, err := a.store.GetFaceClusters(folder)
			if err != nil || len(people) != 1 {
				t.Fatalf("people = %v, error %v, want one", people, err)
			}
			if err := a.RenameFaceCluster(int(people[0].ID), "Mia"); err != nil {
				t.Fatal(err)
			}

			recognizer.look = tt.look
			recognizer.available = !tt.noRecognition
			analyse(photos[1], 120)
			a.runFaceClustering(actor(a.store), folder)

			people, err = a.store.GetFaceClusters(folder)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, person := range people {
				got = append(got, fmt.Sprintf("%s: %d", person.Label, person.PhotoCount))
			}
			slices.Sort(got)
			if fmt.Sprint(got) != tt.want {
				t.Errorf("people = %v, want %s", got, tt.want)
			}
		})
	}
}

// TestReplacedPhoto covers another photo that was copied over an analysed one.
func TestReplacedPhoto(t *testing.T) {
	a := newVLMTestApp(t)
	registry := scoring.NewRegistry()
	registry.Register(&fakeModel{name: "recognizer", available: true})
	a.pipeline = scoring.NewPipeline(registry)

	folder := t.TempDir()
	photo := filepath.Join(folder, "photo.png")
	write := func(width int, modified time.Time) {
		t.Helper()
		if err := imaging.Save(image.NewGray(image.Rect(0, 0, width, 80)), photo); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(photo, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	analyse := func() {
		t.Helper()
		if _, err := a.analysePhoto(t.Context(), actor(a.store), photo); err != nil {
			t.Fatal(err)
		}
	}
	describe := func() {
		t.Helper()
		if err := a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{PhotoPath: photo, FolderPath: folder, Aesthetic: 0.9}); err != nil {
			t.Fatal(err)
		}
	}
	described := func() bool {
		t.Helper()
		score, err := a.store.GetVLMScore(photo)
		if err != nil {
			t.Fatal(err)
		}
		return score != nil
	}

	taken := time.Now().Add(-24 * time.Hour)
	write(100, taken)
	analyse()
	describe()
	if a.needsAnalysis(photo) {
		t.Error("an unchanged photo is analysed again")
	}
	analyse() // as after new models
	if !described() {
		t.Error("an unchanged photo lost its description")
	}

	write(100, taken.Add(-time.Hour)) // the same size and older
	if !a.needsAnalysis(photo) {
		t.Error("an older photo with the same name and size is skipped")
	}
	write(200, taken)
	if !a.needsAnalysis(photo) {
		t.Error("a photo of another size with the same date is skipped")
	}
	analyse()
	if described() {
		t.Error("a replaced photo kept the description of the earlier one")
	}
	if a.needsAnalysis(photo) {
		t.Error("a replaced photo is analysed on every run")
	}
}
