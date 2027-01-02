package app

import (
	"cullsnap/internal/analysis"
	"cullsnap/internal/model"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"math"
	"testing"
)

func TestOverallScoreFollowsDescriptionsAndWeights(t *testing.T) {
	a := newVLMTestApp(t)
	useModels(a, scoring.NewRegistry())
	const sharp, soft, old = "/photos/sharp.jpg", "/photos/soft.jpg", "/photos/old.jpg"
	for _, score := range []storage.AIScore{
		{PhotoPath: sharp, OverallScore: 0.29, SharpnessScore: 1},
		{PhotoPath: soft, OverallScore: 0.1, SharpnessScore: 0.5},
		{PhotoPath: old, OverallScore: 0.42},
	} {
		if err := a.store.SaveAIScore(actor(a.store), &score); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want map[string]float64) {
		t.Helper()
		results, err := a.GetAIResults("/photos")
		if err != nil {
			t.Fatal(err)
		}
		if len(results.Scores) != len(want) {
			t.Fatalf("%s: got %d scores, want %d", when, len(results.Scores), len(want))
		}
		for _, score := range results.Scores {
			photo, err := a.GetPhotoAIScore(score.PhotoPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range []float64{score.OverallScore, photo.Score.OverallScore} {
				if math.Abs(got-want[score.PhotoPath]) > 1e-9 {
					t.Errorf("%s: %s = %v, want %v", when, score.PhotoPath, got, want[score.PhotoPath])
				}
			}
		}
	}
	check("before descriptions", map[string]float64{sharp: 1, soft: 0.5, old: 0.42})

	if err := a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{
		PhotoPath: sharp, FolderPath: "/photos", Aesthetic: 0.2, Composition: 0.4,
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIWeights(analysis.AIWeightsConfig{Sharpness: 0.5, Aesthetic: 0.25, Composition: 0.25}); err != nil {
		t.Fatal(err)
	}
	check("described", map[string]float64{sharp: 0.65, soft: 0.5, old: 0.42})

	if err := a.SetAIWeights(analysis.AIWeightsConfig{Aesthetic: 0.5, Composition: 0.5}); err != nil {
		t.Fatal(err)
	}
	check("new weights", map[string]float64{sharp: 0.3, soft: 0.5, old: 0.42})

	if path, best := a.analysis.BestPhoto([]model.Photo{{Path: sharp}, {Path: soft}, {Path: "/photos/unknown.jpg"}}); path != soft || best != 0.5 {
		t.Errorf("best photo = %s with %v, want %s with 0.5", path, best, soft)
	}
}

func TestComparableScores(t *testing.T) {
	a := newVLMTestApp(t)
	const sharper, blurrier, unknown = "/photos/sharper.jpg", "/photos/blurrier.jpg", "/photos/unknown.jpg"
	for path, quality := range map[string]float64{sharper: 0.95, blurrier: 0.85} {
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{
			PhotoPath: path, FaceCount: 1, SharpnessScore: quality, BestFaceSharpness: quality,
		}); err != nil {
			t.Fatal(err)
		}
	}
	describe := func(path string, score float64) {
		t.Helper()
		if err := a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{
			PhotoPath: path, FolderPath: "/photos", Aesthetic: score, Composition: score,
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, wantSharper, wantBlurrier float64) {
		t.Helper()
		got := a.analysis.ComparableScores([]string{sharper, blurrier, unknown})
		if len(got) != 2 || math.Abs(got[sharper]-wantSharper) > 1e-9 || math.Abs(got[blurrier]-wantBlurrier) > 1e-9 {
			t.Errorf("%s: got %v, want %v and %v", when, got, wantSharper, wantBlurrier)
		}
	}

	describe(sharper, 0.7)
	check("only the sharper photo described", 0.95, 0.85)
	describe(blurrier, 0.9)
	check("both described", 0.8, 0.88)
}
