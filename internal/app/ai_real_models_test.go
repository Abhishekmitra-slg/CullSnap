package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	"github.com/shirou/gopsutil/v3/process"
	"github.com/stretchr/testify/require"
)

// faceEverywhere runs the real face detector, and adds one face to its result. The test
// photos show nobody, and the recognition model only runs on faces.
type faceEverywhere struct{ *scoring.FaceDetectorPlugin }

func (d faceEverywhere) Process(ctx context.Context, img image.Image) (scoring.PluginResult, error) {
	result, err := d.FaceDetectorPlugin.Process(ctx, img)
	bounds := img.Bounds()
	result.Faces = append(result.Faces, scoring.FaceRegion{
		BoundingBox: image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Min.X+bounds.Dx()/2, bounds.Min.Y+bounds.Dy()*3/4),
		Landmarks:   [5][2]float32{{0.3, 0.4}, {0.7, 0.4}, {0.5, 0.6}, {0.35, 0.8}, {0.65, 0.8}},
		Confidence:  1,
	})
	return result, err
}

// TestRealModelsAreLoadedAgain downloads the real models and runs whole analyses, some
// of them cancelled while photos are scored and started again at once. The models are
// freed and loaded again each time in native code, where a mistake would end the app.
func TestRealModelsAreLoadedAgain(t *testing.T) {
	if os.Getenv("CULLSNAP_TEST_MODELS") == "" {
		t.Skip("set CULLSNAP_TEST_MODELS=1 to download and run the real models (270 MB)")
	}

	a, events := newRunningApp(t)
	// Not t.TempDir: Windows cannot delete a loaded library, which would fail the test.
	// The name is not ASCII, as a user name in the path to the models can be.
	runtimeDir, err := os.MkdirTemp("", "cullsnap-modèles-写真-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(runtimeDir) })
	a.Paths = paths.Layout{Runtime: runtimeDir}
	a.settings.current.Store(&AppConfig{AIScoringEnabled: true})
	detector, err := scoring.NewFaceDetectorPlugin(a.Paths.Runtime)
	require.NoError(t, err)
	embedder, err := scoring.NewFaceEmbedderPlugin(a.Paths.Runtime)
	require.NoError(t, err)
	registry := scoring.NewRegistry()
	registry.Register(faceEverywhere{detector})
	registry.Register(embedder)
	eyes, err := scoring.NewEyeStatePlugin(a.Paths.Runtime)
	require.NoError(t, err)
	registry.Register(eyes)
	registry.Register(&scoring.SharpnessPlugin{})
	pipeline := useModels(a, registry)
	t.Cleanup(registry.CloseAll)
	require.NoError(t, a.DownloadAIModels())
	for _, plugin := range registry.GetByCategory(scoring.CategoryRecognition) {
		require.True(t, plugin.Available(), "the recognition model must load")
	}
	afterStart := residentMB(t)
	t.Logf("after start: %d MB", afterStart)

	const photoCount = 40
	folder := t.TempDir()
	for i := range photoCount {
		savePattern(t, filepath.Join(folder, fmt.Sprintf("photo%02d.jpg", i)), uint64(i))
	}
	count := func(name string) int {
		return len(slices.DeleteFunc(events(), func(sent string) bool { return sent != name }))
	}
	waitUntil := func(what string, done func() bool) {
		t.Helper()
		require.Eventually(t, done, 2*time.Minute, time.Millisecond, what)
	}
	idle := func() bool { return !a.analyzer.Running() }

	const rounds = 8
	var first []byte
	var baseline int
	for round := range rounds {
		require.NoError(t, a.ClearAIData(folder, false))
		completed := count("ai:complete")
		if round%2 == 1 {
			progress := count("ai:step-progress")
			require.NoError(t, a.RunAIAnalysis(folder))
			waitUntil("photos are being scored", func() bool { return count("ai:step-progress") > progress })
			require.NoError(t, a.CancelAIAnalysis())
		}
		require.NoError(t, a.RunAIAnalysis(folder))
		waitUntil("the analysis ends", idle)
		require.Equal(t, completed+1, count("ai:complete"), "only the last analysis completes")

		scores, err := a.store.GetAIScoresForFolder(folder)
		require.NoError(t, err)
		require.Len(t, scores, photoCount)
		for i := range scores {
			require.Equal(t, pipeline.Provider(), scores[i].Provider, "every photo is analyzed again")
		}
		faces, err := a.store.GetFaceDetections(filepath.Join(folder, "photo00.jpg"))
		require.NoError(t, err)
		require.NotEmpty(t, faces)
		look := faces[len(faces)-1].Embedding
		require.NotEmpty(t, look)
		if first == nil {
			first = look
		}
		similarity := scoring.CosineSim(analysis.Embedding(first), analysis.Embedding(look))
		require.Greater(t, similarity, float32(0.999), "a model that was loaded again gives the same result")

		used := residentMB(t)
		t.Logf("after analysis %d: %d MB", round+1, used)
		if round == 1 {
			baseline = used // the first runs also fill caches
		}
	}
	// Without giving memory back, Linux gained about 200 MB each time.
	require.Less(t, residentMB(t), baseline+300, "memory must not grow with every analysis")
}

// savePattern writes a photo with random blocks, which differ for every seed.
func savePattern(t *testing.T, path string, seed uint64) {
	t.Helper()
	random := rand.New(rand.NewPCG(seed, 1))
	small := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for y := range 40 {
		for x := range 60 {
			small.Set(x, y, color.RGBA{uint8(random.IntN(256)), uint8(random.IntN(256)), uint8(random.IntN(256)), 255})
		}
	}
	require.NoError(t, imaging.Save(imaging.Resize(small, 2400, 1600, imaging.Linear), path))
}

// residentMB returns the memory that this process holds.
func residentMB(t *testing.T) int {
	t.Helper()
	self, err := process.NewProcess(int32(os.Getpid()))
	require.NoError(t, err)
	info, err := self.MemoryInfo()
	require.NoError(t, err)
	return int(info.RSS >> 20)
}
