package scoring

import (
	"context"
	"errors"
	"image"
	"testing"
)

// mockPlugin is a minimal ScoringPlugin implementation for registry tests.
type mockPlugin struct {
	name      string
	category  PluginCategory
	models    []ModelSpec
	available bool
	initErr   error
	closeErr  error
}

func (m *mockPlugin) Name() string             { return m.name }
func (m *mockPlugin) Category() PluginCategory { return m.category }
func (m *mockPlugin) Models() []ModelSpec      { return m.models }
func (m *mockPlugin) Available() bool          { return m.available }
func (m *mockPlugin) Init(_ string) error      { return m.initErr }
func (m *mockPlugin) Close() error             { return m.closeErr }
func (m *mockPlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{}, nil
}

// helpers

func newDetector(name string, avail bool) *mockPlugin {
	return &mockPlugin{name: name, category: CategoryDetection, available: avail}
}

func newQuality(name string, avail bool) *mockPlugin {
	return &mockPlugin{name: name, category: CategoryQuality, available: avail}
}

func newRecognition(name string, avail bool) *mockPlugin {
	return &mockPlugin{name: name, category: CategoryRecognition, available: avail}
}

// tests

func TestRegistry_RegisterAndGet(t *testing.T) {
	r := NewRegistry()
	p := newDetector("BlazeFace", true)
	r.Register(p)

	got := r.Get("BlazeFace")
	if got == nil {
		t.Fatal("Get() returned nil, want non-nil")
	}
	if got.Name() != "BlazeFace" {
		t.Errorf("Get().Name() = %q, want %q", got.Name(), "BlazeFace")
	}
}

func TestRegistry_Get_NotFound(t *testing.T) {
	r := NewRegistry()
	if got := r.Get("NonExistent"); got != nil {
		t.Errorf("Get() = %v, want nil", got)
	}
}

func TestRegistry_GetByCategory_MultipleDetectors(t *testing.T) {
	r := NewRegistry()
	r.Register(newDetector("DetectorA", true))
	r.Register(newDetector("DetectorB", true))
	r.Register(newQuality("QualityX", true))

	detectors := r.GetByCategory(CategoryDetection)
	if len(detectors) != 2 {
		t.Errorf("GetByCategory(Detection) len = %d, want 2", len(detectors))
	}

	quality := r.GetByCategory(CategoryQuality)
	if len(quality) != 1 {
		t.Errorf("GetByCategory(Quality) len = %d, want 1", len(quality))
	}

	recognition := r.GetByCategory(CategoryRecognition)
	if len(recognition) != 0 {
		t.Errorf("GetByCategory(Recognition) len = %d, want 0", len(recognition))
	}
}

func TestRegistry_Available_RequiresBothDetectionAndQuality(t *testing.T) {
	r := NewRegistry()

	// No plugins → not available.
	if r.Available() {
		t.Error("Available() = true with no plugins, want false")
	}

	// Only a detector.
	r.Register(newDetector("D", true))
	if r.Available() {
		t.Error("Available() = true with only detector, want false")
	}

	// Add a quality plugin → now available.
	r.Register(newQuality("Q", true))
	if !r.Available() {
		t.Error("Available() = false with both detector and quality, want true")
	}
}

func TestRegistry_Available_UnavailablePluginsDontCount(t *testing.T) {
	r := NewRegistry()
	r.Register(newDetector("D", false)) // not available
	r.Register(newQuality("Q", true))

	if r.Available() {
		t.Error("Available() = true when detector is unavailable, want false")
	}
}

func TestRegistry_AllModels_Aggregates(t *testing.T) {
	r := NewRegistry()

	p1 := &mockPlugin{
		name:     "P1",
		category: CategoryDetection,
		models: []ModelSpec{
			{Name: "ModelA", Filename: "a.onnx"},
			{Name: "ModelB", Filename: "b.onnx"},
		},
	}
	p2 := &mockPlugin{
		name:     "P2",
		category: CategoryQuality,
		models: []ModelSpec{
			{Name: "ModelC", Filename: "c.onnx"},
		},
	}
	r.Register(p1)
	r.Register(p2)

	models := r.AllModels()
	if len(models) != 3 {
		t.Errorf("AllModels() len = %d, want 3", len(models))
	}
}

func TestRegistry_InitAll_CriticalError(t *testing.T) {
	r := NewRegistry()
	r.Register(&mockPlugin{
		name:     "BrokenDetector",
		category: CategoryDetection,
		initErr:  errors.New("model file missing"),
	})

	if err := r.InitAll("/lib"); err == nil {
		t.Error("InitAll() = nil, want error for failed Detection plugin")
	}
}

// TestRegistry_InitAll_ContinuesAfterError verifies that a damaged model does not
// keep the other models from loading.
func TestRegistry_InitAll_ContinuesAfterError(t *testing.T) {
	r := NewRegistry()
	first, second := errors.New("first is damaged"), errors.New("second is damaged")
	r.Register(&mockPlugin{name: "A", category: CategoryDetection, initErr: first})
	r.Register(&mockPlugin{name: "B", category: CategoryQuality, initErr: second})
	if err := r.InitAll("/lib"); !errors.Is(err, first) || !errors.Is(err, second) {
		t.Errorf("InitAll() = %v, want both errors", err)
	}
}

func TestRegistry_InitAll_RecognitionErrorSkipped(t *testing.T) {
	r := NewRegistry()
	r.Register(&mockPlugin{
		name:     "BrokenRecognition",
		category: CategoryRecognition,
		initErr:  errors.New("optional model missing"),
	})

	if err := r.InitAll("/lib"); err != nil {
		t.Errorf("InitAll() = %v, want nil (recognition errors are non-fatal)", err)
	}
}

func TestRegistry_InitAll_ExpressionErrorSkipped(t *testing.T) {
	r := NewRegistry()
	r.Register(&mockPlugin{
		name:     "BrokenEyes",
		category: CategoryExpression,
		initErr:  errors.New("damaged model"),
	})

	if err := r.InitAll("/lib"); err != nil {
		t.Errorf("InitAll() = %v, want nil (the eye check is optional)", err)
	}
}

func TestRegistry_PluginStatuses(t *testing.T) {
	r := NewRegistry()
	r.Register(newDetector("D", true))
	r.Register(newQuality("Q", false))

	statuses := r.PluginStatuses()
	if len(statuses) != 2 {
		t.Fatalf("PluginStatuses() len = %d, want 2", len(statuses))
	}

	byName := make(map[string]PluginStatus, len(statuses))
	for _, s := range statuses {
		byName[s.Name] = s
	}

	if s := byName["D"]; !s.Available || s.Category != "detection" {
		t.Errorf("status D = %+v, want available detection", s)
	}
	if s := byName["Q"]; s.Available || s.Category != "quality" {
		t.Errorf("status Q = %+v, want unavailable quality", s)
	}
}

func TestRegistry_CloseAll_LogsErrors(t *testing.T) {
	r := NewRegistry()
	r.Register(&mockPlugin{
		name:     "CloseErr",
		category: CategoryDetection,
		closeErr: errors.New("close failed"),
	})
	r.Register(newQuality("Q", true))

	// Should not panic and should not return an error.
	r.CloseAll()
}

// TestRegistryDownloadableModels verifies that a model nobody can download yet
// does not count as missing, which made every new setup end in an error.
func TestRegistryDownloadableModels(t *testing.T) {
	r := NewRegistry()
	r.Register(&FaceDetectorPlugin{})
	r.Register(&FaceEmbedderPlugin{})
	r.Register(&SharpnessPlugin{})

	want := 0
	for _, spec := range r.AllModels() {
		if spec.URL != "" {
			want++
		}
	}
	got := r.DownloadableModels()
	if len(got) != want {
		t.Errorf("got %d models, want %d", len(got), want)
	}
	for _, spec := range got {
		if spec.URL == "" {
			t.Errorf("%s has no download URL", spec.Name)
		}
	}
}

// unloadablePlugin counts how often its memory is freed.
type unloadablePlugin struct {
	mockPlugin
	unloads int
}

func (p *unloadablePlugin) Unload() { p.unloads++ }

// TestRegistry_Unload verifies that models are freed and that plugins without models
// are left alone.
func TestRegistry_Unload(t *testing.T) {
	r := NewRegistry()
	withModel := &unloadablePlugin{mockPlugin: mockPlugin{name: "model", category: CategoryDetection, available: true}}
	r.Register(withModel)
	r.Register(newQuality("plain", true))

	NewPipeline(r).Unload()

	if withModel.unloads != 1 {
		t.Errorf("unloaded %d times, want 1", withModel.unloads)
	}
	if !r.Available() {
		t.Error("the registry must stay available after freeing memory")
	}
}
