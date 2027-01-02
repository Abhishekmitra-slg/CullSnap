package analysis

import (
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"os"
	"path/filepath"
	"testing"
)

// modelWithFile is a recognition model that is installed as model.onnx.
type modelWithFile struct{ fakeModel }

func (m *modelWithFile) Models() []scoring.ModelSpec {
	return []scoring.ModelSpec{{Name: m.name, Filename: "model.onnx"}}
}

// TestRecognitionDamaged verifies that a model that was never downloaded is not
// reported as damaged, because recognising people is optional.
func TestRecognitionDamaged(t *testing.T) {
	runtime := t.TempDir()
	model := &modelWithFile{fakeModel{name: "recognizer"}}
	a := &Runner{layout: func() (paths.Layout, error) { return paths.Layout{Runtime: runtime}, nil }, registry: scoring.NewRegistry()}
	a.registry.Register(model)

	if a.recognitionDamaged() {
		t.Error("a model that is not installed is reported as damaged")
	}
	if err := os.MkdirAll(filepath.Join(runtime, "models"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "models", "model.onnx"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !a.recognitionDamaged() {
		t.Error("a model that could not be loaded is not reported")
	}
	model.available = true
	if a.recognitionDamaged() {
		t.Error("a loaded model is reported as damaged")
	}
}

// twoModels is a plugin with one small and one large model to download.
type twoModels struct{ fakeModel }

func (m *twoModels) Models() []scoring.ModelSpec {
	return []scoring.ModelSpec{
		{Name: "small", Filename: "small.onnx", URL: "https://example.invalid/small", Size: 7},
		{Name: "large", Filename: "large.onnx", URL: "https://example.invalid/large", Size: 270},
	}
}

func TestMissingModelBytes(t *testing.T) {
	runtime := t.TempDir()
	a := &Runner{layout: func() (paths.Layout, error) { return paths.Layout{Runtime: runtime}, nil }, registry: scoring.NewRegistry()}
	a.registry.Register(&twoModels{fakeModel{name: "detector"}})
	if got := a.missingModelBytes(); got != 277 {
		t.Errorf("with no file, missing = %d, want 277", got)
	}
	if err := os.MkdirAll(filepath.Join(runtime, "models"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "models", "large.onnx"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := a.missingModelBytes(); got != 7 {
		t.Errorf("with the large model there, missing = %d, want 7", got)
	}
}
