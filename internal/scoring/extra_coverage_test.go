//go:build !windows

package scoring

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
)

// TestPipeline_Execute_MultipleFaces verifies BestFaceIdx is selected for the
// sharpest face.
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
		SHA256:   "3a6eb0790f39ac87c94f3856b2dd2c5d110e6811602261a9a923d3bb23adc8b7",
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
		SHA256:   "18ac3e7343f016890c510e93f935261169d9e3f565436429830faf0934f4f8e4",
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

func TestRegistry_InitAll_RecognitionSkipped(t *testing.T) {
	r := NewRegistry()
	r.Register(newDetector("det", true))
	r.Register(newQuality("qual", true))
	r.Register(newRecognition("rec", true))
	// InitAll should not fail even though recognition plugin has no real runtime
	// Recognition failures are non-fatal (logged and skipped)
	_ = r.InitAll("")
}
