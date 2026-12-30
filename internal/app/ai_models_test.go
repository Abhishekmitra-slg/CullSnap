package app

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
	a := &App{Paths: paths.Layout{Runtime: runtime}, registry: scoring.NewRegistry()}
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
