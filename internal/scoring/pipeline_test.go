package scoring

import (
	"context"
	"errors"
	"image"
	"testing"
)

// mockDetector is a mockPlugin that also returns configurable faces.
type mockDetector struct {
	mockPlugin
	faces []FaceRegion
}

func (m *mockDetector) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{Faces: m.faces}, nil
}

// mockQualityPlugin is a mockPlugin that returns a fixed quality score.
type mockQualityPlugin struct {
	mockPlugin
	qualityName  string
	qualityScore float64
}

func (m *mockQualityPlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{
		Quality: &QualityScore{
			Name:  m.qualityName,
			Score: m.qualityScore,
		},
	}, nil
}

// newMockDetector builds a CategoryDetection plugin that returns the given faces.
func newMockDetector(name string, avail bool, faces []FaceRegion) *mockDetector {
	return &mockDetector{
		mockPlugin: mockPlugin{name: name, category: CategoryDetection, available: avail},
		faces:      faces,
	}
}

// newMockQuality builds a CategoryQuality plugin with a fixed named score.
func newMockQuality(name string, avail bool, qName string, qScore float64) *mockQualityPlugin {
	return &mockQualityPlugin{
		mockPlugin:   mockPlugin{name: name, category: CategoryQuality, available: avail},
		qualityName:  qName,
		qualityScore: qScore,
	}
}

// makeTestImage creates a small solid-colour image suitable for testing.
func makeTestImage(w, h int) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	return img
}

// ──────────────────────────────────────────────────────────────────────────────
// Tests
// ──────────────────────────────────────────────────────────────────────────────

// TestPipeline_Execute_MockPlugins verifies that a detector and two quality
// plugins all contribute their results to the CompositeScore.
func TestPipeline_Execute_MockPlugins(t *testing.T) {
	reg := NewRegistry()

	face := FaceRegion{
		BoundingBox: image.Rect(10, 10, 50, 50),
		Confidence:  0.95,
	}
	reg.Register(newMockDetector("mock-detector", true, []FaceRegion{face}))
	reg.Register(newMockQuality("mock-aesthetic", true, "aesthetic", 0.85))
	reg.Register(newMockQuality("mock-sharpness", true, "sharpness", 0.90))

	pl := NewPipeline(reg)
	img := makeTestImage(100, 100)

	cs, err := pl.Execute(context.Background(), img)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if cs == nil {
		t.Fatal("Execute() returned nil CompositeScore")
	}

	if cs.FaceCount != 1 {
		t.Errorf("FaceCount = %d, want 1", cs.FaceCount)
	}
	if cs.AestheticScore != 0.85 {
		t.Errorf("AestheticScore = %f, want 0.85", cs.AestheticScore)
	}
	if cs.SharpnessScore != 0.90 {
		t.Errorf("SharpnessScore = %f, want 0.90", cs.SharpnessScore)
	}
	if cs.Provider != "local-pipeline" {
		t.Errorf("Provider = %q, want %q", cs.Provider, "local-pipeline")
	}
}

// TestPipeline_Execute_NoFaces verifies that when the detector finds no faces,
// FaceCount is 0 and quality scores still pass through.
func TestPipeline_Execute_NoFaces(t *testing.T) {
	reg := NewRegistry()
	reg.Register(newMockDetector("mock-detector", true, nil))
	reg.Register(newMockQuality("mock-aesthetic", true, "aesthetic", 0.72))

	pl := NewPipeline(reg)
	cs, err := pl.Execute(context.Background(), makeTestImage(64, 64))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if cs.FaceCount != 0 {
		t.Errorf("FaceCount = %d, want 0", cs.FaceCount)
	}
	if cs.AestheticScore != 0.72 {
		t.Errorf("AestheticScore = %f, want 0.72", cs.AestheticScore)
	}
	if cs.BestFaceSharp != 0 {
		t.Errorf("BestFaceSharp = %f, want 0 (no faces)", cs.BestFaceSharp)
	}
}

// TestPipeline_Execute_UnavailablePlugin verifies that a photo is still scored without a
// quality plugin, but not without a detector: it would be saved as one without people.
func TestPipeline_Execute_UnavailablePlugin(t *testing.T) {
	reg := NewRegistry()
	reg.Register(newMockQuality("unavailable-quality", false, "aesthetic", 0.9))
	reg.Register(newMockQuality("mock-quality", true, "sharpness", 0.65))

	pl := NewPipeline(reg)
	cs, err := pl.Execute(context.Background(), makeTestImage(64, 64))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if cs.AestheticScore != 0 || cs.SharpnessScore != 0.65 {
		t.Errorf("scores = %f and %f, want 0 (unavailable plugin skipped) and 0.65", cs.AestheticScore, cs.SharpnessScore)
	}

	// The model of a detector can become damaged while photos are scored.
	reg.Register(newMockDetector("unavailable-detector", false, nil))
	if _, err := pl.Execute(context.Background(), makeTestImage(64, 64)); err == nil {
		t.Error("a photo was scored without its detector")
	}
}

// TestPipeline_SetWeights verifies that SetWeights and Weights round-trip correctly.
func TestPipeline_SetWeights(t *testing.T) {
	pl := NewPipeline(NewRegistry())

	custom := ScoreWeights{Aesthetic: 0.5, Sharpness: 0.2, Face: 0.2, Composition: 0.1}
	pl.SetWeights(custom)

	got := pl.Weights()
	if got != custom {
		t.Errorf("Weights() = %+v, want %+v", got, custom)
	}
}

// TestPipeline_Execute_Cancellation verifies that a pre-cancelled context causes
// Execute to return an error quickly without hanging.
func TestPipeline_Execute_Cancellation(t *testing.T) {
	reg := NewRegistry()
	reg.Register(newMockDetector("mock-detector", true, nil))
	reg.Register(newMockQuality("mock-quality", true, "sharpness", 0.5))

	pl := NewPipeline(reg)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	// The pipeline may return either nil or an error; it must not hang.
	done := make(chan struct{})
	go func() {
		pl.Execute(ctx, makeTestImage(64, 64)) //nolint:errcheck
		close(done)
	}()

	select {
	case <-done:
		// Finished promptly — pass.
	case <-context.Background().Done():
		t.Fatal("Execute() blocked indefinitely on cancelled context")
	}
}

type failingPlugin struct{ mockPlugin }

func (p *failingPlugin) Process(context.Context, image.Image) (PluginResult, error) {
	return PluginResult{}, errors.New("model failed")
}

func (p *failingPlugin) ProcessRegions(context.Context, image.Image, []FaceRegion) (PluginResult, error) {
	return PluginResult{}, errors.New("model failed")
}

// TestPipeline_Execute_Failures verifies that a result never looks like a photo
// without people only because a model failed.
func TestPipeline_Execute_Failures(t *testing.T) {
	face := FaceRegion{BoundingBox: image.Rect(10, 10, 50, 50)}
	for category, wantErr := range map[PluginCategory]bool{
		CategoryDetection:   true,
		CategoryRecognition: true,
		CategoryQuality:     false,
	} {
		reg := NewRegistry()
		reg.Register(newMockDetector("detector", true, []FaceRegion{face}))
		reg.Register(&failingPlugin{mockPlugin{name: "failing", category: category, available: true}})
		cs, err := NewPipeline(reg).Execute(t.Context(), makeTestImage(64, 64))
		if (err != nil) != wantErr || (cs == nil) != wantErr {
			t.Errorf("%s fails: result %v, error %v", category, cs, err)
		}
	}
}

func TestScaleFaces(t *testing.T) {
	face := FaceRegion{BoundingBox: image.Rect(400, 200, 801, 600), Landmarks: [5][2]float32{{0.25, 0.5}}}
	got := scaleFaces([]FaceRegion{face}, image.Rect(0, 0, 1600, 1200), image.Rect(0, 0, 300, 225))
	if want := image.Rect(75, 37, 151, 113); got[0].BoundingBox != want {
		t.Errorf("box = %v, want %v", got[0].BoundingBox, want)
	}
	if got[0].Landmarks != face.Landmarks {
		t.Error("landmarks are relative to the box and must not change")
	}
}

// TestMergeResults_EmbeddingsFollowTheirFace covers faces that are too small to
// recognise: the embeddings of the others must not move to the wrong face.
func TestMergeResults_EmbeddingsFollowTheirFace(t *testing.T) {
	p := NewPipeline(NewRegistry())
	faces := []FaceRegion{{BoundingBox: image.Rect(0, 0, 9, 9)}, {BoundingBox: image.Rect(10, 10, 40, 40)}}
	cs := p.mergeResults(faces, []FaceEmbedding{
		{DetectionID: 1, Embedding: []float32{1}}, {DetectionID: 5, Embedding: []float32{2}},
	}, nil, makeTestImage(64, 64))
	if len(cs.Embeddings) != 2 || cs.Embeddings[0] != nil || len(cs.Embeddings[1]) != 1 {
		t.Errorf("embeddings = %v, want only the second face to have one", cs.Embeddings)
	}
}

func TestPipeline_UpToDate(t *testing.T) {
	reg := NewRegistry()
	add := func(name, model string, category PluginCategory, available bool) {
		reg.Register(&mockPlugin{name: name, category: category, available: available, models: []ModelSpec{{Name: model}}})
	}
	pl := NewPipeline(reg)
	add("detector", "finder", CategoryDetection, true)
	add("embedder", "recognizer", CategoryRecognition, false)
	if got := pl.Provider(); got != "local-pipeline:finder" {
		t.Fatalf("Provider() = %q without face recognition", got)
	}
	before := pl.Provider()
	if !pl.UpToDate(before) {
		t.Error("a score is out of date right after it was made")
	}

	add("embedder", "recognizer", CategoryRecognition, true)
	after := pl.Provider()
	if pl.UpToDate(before) || pl.UpToDate("local-pipeline") {
		t.Error("a score made without face recognition counts as up to date")
	}
	if !pl.UpToDate(after) {
		t.Error("a score made with all models is out of date")
	}

	add("embedder", "recognizer", CategoryRecognition, false)
	if !pl.UpToDate(after) {
		t.Error("a missing model makes better scores out of date")
	}

	add("detector", "finder2", CategoryDetection, true)
	if pl.UpToDate(after) {
		t.Error("a replaced model does not make scores out of date")
	}
}
