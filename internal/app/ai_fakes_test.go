package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/jobs"
	"cullsnap/internal/scoring"
	"encoding/binary"
	"errors"
	"image"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testModels leads from a test app to the models it scores with.
var testModels sync.Map

func useModels(a *App, registry *scoring.Registry) *scoring.Pipeline {
	pipeline := scoring.NewPipeline(registry)
	a.analyzer.Use(registry, pipeline)
	testModels.Store(a, registry)
	return pipeline
}

func modelsOf(a *App) *scoring.Registry {
	registry, _ := testModels.Load(a)
	return registry.(*scoring.Registry)
}

// heldRun keeps an analysis running until release is closed.
type heldRun struct {
	analysis.PaidRun
	release chan struct{}
}

func (heldRun) Register(context.CancelFunc) {}
func (heldRun) End(*jobs.Handle)            {}
func (h heldRun) Prepare() error {
	<-h.release
	return errors.New("the held analysis ends here")
}

// holdAnalysis starts an analysis that does nothing until release is called.
func holdAnalysis(t *testing.T, a *App) (release func()) {
	t.Helper()
	held := heldRun{release: make(chan struct{})}
	require.NoError(t, a.analyzer.Begin(t.TempDir(), held))
	release = sync.OnceFunc(func() {
		close(held.release)
		require.Eventually(t, func() bool { return !a.analyzer.Running() }, time.Minute, time.Millisecond)
	})
	t.Cleanup(release)
	return release
}

// personVector returns the embedding of a face of one of several people.
func personVector(person int) []float32 {
	v := make([]float32, 8)
	v[person] = 1
	return v
}

// embeddingBytes is a face embedding as the database keeps it.
func embeddingBytes(fs []float32) []byte {
	buf := make([]byte, len(fs)*4)
	for i, f := range fs {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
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
