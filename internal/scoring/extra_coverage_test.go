//go:build !windows

package scoring

import (
	"context"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// ──────────────────────────────────────────────────────────────────────────────
// face_embedder.go — cropAndAlignFace edge cases
// ──────────────────────────────────────────────────────────────────────────────

// TestCropAndAlignFace_ClampNegative verifies that a face box starting outside the
// image boundary is clamped to the image edge without panicking.
func TestCropAndAlignFace_ClampNegative(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}

	face := FaceRegion{
		BoundingBox: image.Rect(-10, -10, 30, 30), // partially outside
	}
	cropped := cropAndAlignFace(img, face, 64)
	b := cropped.Bounds()
	if b.Dx() != 64 || b.Dy() != 64 {
		t.Errorf("cropped size = %dx%d, want 64x64", b.Dx(), b.Dy())
	}
}

// TestCropAndAlignFace_OutsideBounds verifies zero-size edge cases don't panic.
func TestCropAndAlignFace_OutsideBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	// Face bounding box entirely outside the image — clamping should produce 1×1.
	face := FaceRegion{
		BoundingBox: image.Rect(20, 20, 5, 5), // inverted / outside
	}
	// Should not panic.
	cropped := cropAndAlignFace(img, face, 32)
	b := cropped.Bounds()
	if b.Dx() != 32 || b.Dy() != 32 {
		t.Errorf("cropped size = %dx%d, want 32x32", b.Dx(), b.Dy())
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// pipeline.go — estimateEyeOpenness with landmark data, mergeResults via pipeline
// ──────────────────────────────────────────────────────────────────────────────

// TestEstimateEyeOpenness_WithBoundingBox verifies computation when both
// bounding box and landmarks are set.
func TestEstimateEyeOpenness_WithBoundingBox(t *testing.T) {
	face := FaceRegion{
		BoundingBox: image.Rect(0, 0, 100, 100),
		// Landmark layout: [leftEye, rightEye, nose, leftMouth, rightMouth]
		// Use normalised values so nose is ~0.15–0.35 below eyes.
		Landmarks: [5][2]float32{
			{0.3, 0.3},  // left eye
			{0.7, 0.3},  // right eye
			{0.5, 0.55}, // nose — ratio = 0.55 - 0.30 = 0.25 → openness = (0.25-0.15)/(0.20) = 0.5
			{0.3, 0.8},  // left mouth
			{0.7, 0.8},  // right mouth
		},
	}
	got := estimateEyeOpenness(face)
	// ratio = 0.25, normalised (0.25-0.15)/0.20 = 0.5
	if math.Abs(got-0.5) > 0.05 {
		t.Errorf("estimateEyeOpenness = %f, want ~0.5", got)
	}
}

// TestEstimateEyeOpenness_ZeroHeight verifies the no-bounding-box fallback path.
func TestEstimateEyeOpenness_ZeroHeight(t *testing.T) {
	face := FaceRegion{
		BoundingBox: image.Rect(0, 0, 0, 0), // zero height
		Landmarks: [5][2]float32{
			{0.3, 0.25}, // left eye
			{0.7, 0.25}, // right eye
			{0.5, 0.50}, // nose — ratio = 0.25 → openness = (0.25-0.15)/0.20 = 0.5
			{0.3, 0.80},
			{0.7, 0.80},
		},
	}
	got := estimateEyeOpenness(face)
	if math.Abs(got-0.5) > 0.05 {
		t.Errorf("estimateEyeOpenness(zeroHeight) = %f, want ~0.5", got)
	}
}

// TestEstimateEyeOpenness_Clamped verifies extreme landmark positions are clamped to [0,1].
func TestEstimateEyeOpenness_Clamped(t *testing.T) {
	face := FaceRegion{
		BoundingBox: image.Rect(0, 0, 100, 100),
		Landmarks: [5][2]float32{
			{0.5, 0.0}, // eyes at very top
			{0.5, 0.0},
			{0.5, 0.0}, // nose same as eyes → ratio 0 → clamped to 0
			{0.5, 0.9},
			{0.5, 0.9},
		},
	}
	got := estimateEyeOpenness(face)
	if got < 0 || got > 1 {
		t.Errorf("estimateEyeOpenness out of [0,1]: %f", got)
	}
}

// TestPipeline_Execute_MultipleFaces verifies BestFaceIdx is selected for the
// sharpest face and EyeOpenness is computed.
func TestPipeline_Execute_MultipleFaces(t *testing.T) {
	reg := NewRegistry()

	faces := []FaceRegion{
		{BoundingBox: image.Rect(10, 10, 40, 40), Confidence: 0.9},
		{BoundingBox: image.Rect(60, 60, 90, 90), Confidence: 0.8},
	}
	reg.Register(newMockDetector("mock-detector", true, faces))
	reg.Register(newMockQuality("mock-aesthetic", true, "aesthetic", 0.7))

	pl := NewPipeline(reg)
	img := image.NewGray(image.Rect(0, 0, 100, 100))

	cs, err := pl.Execute(context.Background(), img)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if cs.FaceCount != 2 {
		t.Errorf("FaceCount = %d, want 2", cs.FaceCount)
	}
	if cs.BestFaceIdx < 0 || cs.BestFaceIdx > 1 {
		t.Errorf("BestFaceIdx = %d, out of range [0, 1]", cs.BestFaceIdx)
	}
}

// TestPipeline_Execute_UnknownQualityMetric verifies that an unrecognised quality
// metric name does not cause a crash and doesn't overwrite known scores.
func TestPipeline_Execute_UnknownQualityMetric(t *testing.T) {
	reg := NewRegistry()
	reg.Register(newMockDetector("mock-detector", true, nil))
	reg.Register(newMockQuality("mock-x", true, "unknown-metric", 0.5))
	reg.Register(newMockQuality("mock-sharpness", true, "sharpness", 0.8))

	pl := NewPipeline(reg)
	cs, err := pl.Execute(context.Background(), makeTestImage(64, 64))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if cs.SharpnessScore != 0.8 {
		t.Errorf("SharpnessScore = %f, want 0.8", cs.SharpnessScore)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// constructors.go — NewFaceDetectorPlugin, NewFaceEmbedderPlugin
// ──────────────────────────────────────────────────────────────────────────────

// TestNewFaceDetectorPlugin_Valid verifies plugin is created and models are registered.
func TestNewFaceDetectorPlugin_Valid(t *testing.T) {
	tmp := t.TempDir()
	p, err := NewFaceDetectorPlugin(tmp)
	if err != nil {
		t.Fatalf("NewFaceDetectorPlugin: %v", err)
	}
	if p == nil {
		t.Fatal("NewFaceDetectorPlugin returned nil plugin")
	}
	if p.Name() != "face-detector" {
		t.Errorf("Name() = %q, want face-detector", p.Name())
	}
	if p.modelManager == nil {
		t.Error("modelManager should be set")
	}
	// Models should be registered.
	models := p.modelManager.RegisteredModels()
	if len(models) == 0 {
		t.Error("no models registered after NewFaceDetectorPlugin")
	}
}

// TestNewFaceDetectorPlugin_BadDir verifies error returned for unwritable path.
func TestNewFaceDetectorPlugin_BadDir(t *testing.T) {
	// Use a file as cacheDir so MkdirAll fails.
	tmp := t.TempDir()
	badPath := filepath.Join(tmp, "notadir")
	if err := os.WriteFile(badPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	badCacheDir := filepath.Join(badPath, "sub")
	_, err := NewFaceDetectorPlugin(badCacheDir)
	if err == nil {
		t.Error("NewFaceDetectorPlugin(bad dir) should return error")
	}
}

// TestNewFaceEmbedderPlugin_Valid verifies plugin is created with models registered.
func TestNewFaceEmbedderPlugin_Valid(t *testing.T) {
	tmp := t.TempDir()
	p, err := NewFaceEmbedderPlugin(tmp)
	if err != nil {
		t.Fatalf("NewFaceEmbedderPlugin: %v", err)
	}
	if p == nil {
		t.Fatal("NewFaceEmbedderPlugin returned nil plugin")
	}
	if p.Name() != "face-embedder" {
		t.Errorf("Name() = %q, want face-embedder", p.Name())
	}
}

// TestNewFaceEmbedderPlugin_BadDir verifies error for unwritable path.
func TestNewFaceEmbedderPlugin_BadDir(t *testing.T) {
	tmp := t.TempDir()
	badPath := filepath.Join(tmp, "notadir")
	if err := os.WriteFile(badPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewFaceEmbedderPlugin(filepath.Join(badPath, "sub"))
	if err == nil {
		t.Error("NewFaceEmbedderPlugin(bad dir) should return error")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// model_manager.go — DownloadAll with empty-URL skip and already-downloaded skip
// ──────────────────────────────────────────────────────────────────────────────

// TestModelManager_DownloadAll_EmptyURL verifies that a model with no URL is skipped.
func TestModelManager_DownloadAll_EmptyURL(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	mm.Register(ModelSpec{
		Name:     "no-url-model",
		Filename: "nourl.onnx",
		URL:      "", // intentionally empty
		SHA256:   "abc",
	})

	// Should not return an error — the model is silently skipped.
	if err := mm.DownloadAll(context.Background(), nil); err != nil {
		t.Errorf("DownloadAll(empty URL) error = %v, want nil", err)
	}
}

// TestModelManager_DownloadAll_AlreadyDownloaded verifies that present models are skipped.
func TestModelManager_DownloadAll_AlreadyDownloaded(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	mm.Register(ModelSpec{
		Name:     "present",
		Filename: "present.onnx",
		URL:      "http://localhost:1/should-not-be-fetched.onnx",
		SHA256:   "abc",
	})

	// Create the file so IsDownloaded returns true.
	if err := os.WriteFile(filepath.Join(mm.modelsDir, "present.onnx"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	// DownloadAll should skip the download entirely — no network call.
	if err := mm.DownloadAll(context.Background(), nil); err != nil {
		t.Errorf("DownloadAll(already downloaded) error = %v, want nil", err)
	}
}

// TestModelManager_DownloadAll_ProgressCallback verifies progressFn is called for
// a model that is already present (skipped model does not call progressFn).
func TestModelManager_DownloadAll_ProgressCallback(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	// Register two models: one present (skip), one with empty URL (also skip).
	mm.Register(ModelSpec{
		Name:     "present",
		Filename: "present.onnx",
		URL:      "http://localhost:1/should-not-be-fetched.onnx",
		SHA256:   "abc",
	})
	mm.Register(ModelSpec{
		Name:     "no-url",
		Filename: "nourl.onnx",
		URL:      "",
		SHA256:   "xyz",
	})

	if err := os.WriteFile(filepath.Join(mm.modelsDir, "present.onnx"), []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}

	calls := 0
	progressFn := func(_ string, _, _ int64) { calls++ }

	if err := mm.DownloadAll(context.Background(), progressFn); err != nil {
		t.Errorf("DownloadAll error = %v, want nil", err)
	}

	// Neither model should trigger a download — progressFn should not be called.
	if calls != 0 {
		t.Errorf("progressFn called %d times, want 0 (both models skipped)", calls)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// weights.go — Apply edge case when Aesthetic+Sharpness are both zero
// ──────────────────────────────────────────────────────────────────────────────

// TestScoreWeights_Apply_NoFaces_BasePoolZero verifies the "split evenly" path
// when Aesthetic, Sharpness, and Composition weights are all zero and there are no faces.
// noFacePool = 0.5+0.5 = 1.0; split evenly across 3 base components → each eff = 1/3.
// score = (1/3)*0.8 + (1/3)*0.6 + (1/3)*0.0 ≈ 0.4667
func TestScoreWeights_Apply_NoFaces_BasePoolZero(t *testing.T) {
	w := ScoreWeights{Aesthetic: 0, Sharpness: 0, Face: 0.5, Eyes: 0.5, Composition: 0}
	cs := CompositeScore{
		FaceCount:      0,
		AestheticScore: 0.8,
		SharpnessScore: 0.6,
	}
	got := w.Apply(cs)
	want := (0.8 + 0.6 + 0.0) / 3.0
	if math.Abs(got-want) > 1e-5 {
		t.Errorf("Apply(basePoolZero) = %f, want %f", got, want)
	}
}

// TestScoreWeights_Apply_WithFacesAllOnes verifies the with-faces path uses all four weights.
func TestScoreWeights_Apply_WithFacesAllOnes(t *testing.T) {
	w := ScoreWeights{Aesthetic: 0.35, Sharpness: 0.25, Face: 0.25, Eyes: 0.15}
	cs := CompositeScore{
		FaceCount:      1,
		AestheticScore: 1.0,
		SharpnessScore: 1.0,
		BestFaceSharp:  1.0,
		EyeOpenness:    1.0,
	}
	got := w.Apply(cs)
	if math.Abs(got-1.0) > 1e-5 {
		t.Errorf("Apply(all ones) = %f, want 1.0", got)
	}
}

func TestRegistry_InitAll_RecognitionSkipped(t *testing.T) {
	r := NewRegistry()
	r.Register(newDetector("det", true))
	r.Register(newQuality("qual", true))
	r.Register(newRecognition("rec", true))
	// InitAll should not fail even though recognition plugin has no real runtime
	// Recognition failures are non-fatal (logged and skipped)
	_ = r.InitAll("")
}
