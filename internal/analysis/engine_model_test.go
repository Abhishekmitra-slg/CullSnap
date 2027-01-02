package analysis

import (
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"cullsnap/internal/work"
	"errors"
	"image"
	"image/color"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cullImage "cullsnap/internal/image"

	"github.com/disintegration/imaging"
)

const testVLMModel = "gemma-4-e2b-it"

// newTestEngine returns an engine on a real database, with a manager that has no
// model yet. running is what it is told about analyses.
func newTestEngine(t *testing.T) (e *Engine, running *atomic.Bool) {
	t.Helper()
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	host := &work.Host{}
	host.Start(t.Context(), nil)
	running = &atomic.Bool{}
	e = NewEngine(EngineDeps{
		Work:            host,
		Store:           store,
		Jobs:            &jobs.List{},
		Thumbs:          func() *cullImage.ThumbCache { return nil },
		AnalysisRunning: running.Load,
	})
	e.Use(vlm.NewManager(vlm.DefaultManagerConfig(), nil), vlm.HardwareProfile{})
	return e, running
}

// installTestVLMModel creates sparse files of the size that the registry expects.
func installTestVLMModel(t *testing.T, cullsnapDir string) vlm.ModelEntry {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("multi-gigabyte sparse files are not practical on Windows, which has no engine build")
	}
	entry, err := installableVLMModel(testVLMModel, "mlx")
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{vlm.LlamaServerBinaryPath(cullsnapDir): 1}
	for _, file := range entry.Files() {
		sizes[vlm.ModelDownloadPath(cullsnapDir, file.Filename)] = file.SizeBytes
	}
	for path, size := range sizes {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
	}
	return entry
}

// TestVLMModelSurvivesRestart is the regression test for photo descriptions
// silently turning off after the app was closed and opened again.
func TestVLMModelSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	entry := installTestVLMModel(t, dir)

	first, _ := newTestEngine(t)
	if err := first.useVLMModel(dir, entry.Name, entry.Backend); err != nil {
		t.Fatal(err)
	}
	if err := first.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		t.Fatal(err)
	}

	restarted, _ := newTestEngine(t)
	restarted.store = first.store
	restarted.restore(dir)
	if !restarted.manager.HasProvider() {
		t.Fatal("the model was forgotten after a restart")
	}
	status := restarted.Status()
	if status.ModelName != testVLMModel || status.SetupIssue != "" {
		t.Errorf("status after restart = %+v", status)
	}
}

func TestRestoreVLMModelReportsUnusableSetup(t *testing.T) {
	dir := t.TempDir()
	entry := installTestVLMModel(t, dir)
	if err := os.Remove(vlm.ModelDownloadPath(dir, entry.Projector.Filename)); err != nil {
		t.Fatal(err)
	}
	a, _ := newTestEngine(t)
	if err := a.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		t.Fatal(err)
	}

	a.restore(dir)
	if a.manager.HasProvider() {
		t.Error("an incomplete model must not be used")
	}
	if a.Status().SetupIssue == "" || a.DetailedStatus().SetupIssue == "" {
		t.Error("the user is not told that the model needs to be set up again")
	}

	// Deleting the unusable model is the way out for someone who no longer wants it.
	if err := a.deleteVLMModel(dir); err != nil {
		t.Fatal(err)
	}
	if issue := a.Status().SetupIssue; issue != "" {
		t.Errorf("issue after delete = %q, want none", issue)
	}
	if _, err := os.Stat(vlm.ModelDownloadPath(dir, entry.Filename)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("model file still there: %v", err)
	}
	if name, _ := a.store.GetConfig(vlm.ConfigKeyModelName); name != "" {
		t.Errorf("model %q would be restored after it was deleted", name)
	}
}

func TestRestoreVLMModelWithoutSetup(t *testing.T) {
	a, _ := newTestEngine(t)
	a.restore(t.TempDir())
	if a.manager.HasProvider() || a.SetupIssue() != "" {
		t.Error("an app without a model should have neither a provider nor an issue")
	}
}

func TestLockVLMSetup(t *testing.T) {
	a, running := newTestEngine(t)
	running.Store(true)
	if err := a.lockSetup(); !errors.Is(err, errVLMAnalysisBusy) {
		t.Errorf("during an analysis: %v, want errVLMAnalysisBusy", err)
	}
	running.Store(false)
	if err := a.lockSetup(); err != nil {
		t.Fatal(err)
	}
	if err := a.deleteVLMModel(t.TempDir()); !errors.Is(err, errVLMSetupBusy) {
		t.Errorf("delete during a download: %v, want errVLMSetupBusy", err)
	}
	a.setupMu.Unlock()
}

// TestActivateVLMModelWaitsForAnalysis verifies that a finished download neither
// cuts off a running analysis nor loses the choice while it waits.
func TestActivateVLMModelWaitsForAnalysis(t *testing.T) {
	dir := t.TempDir()
	entry := installTestVLMModel(t, dir)
	a, running := newTestEngine(t)
	running.Store(true)

	done := make(chan error, 1)
	go func() { done <- a.activateVLMModel(dir, entry) }()
	select {
	case err := <-done:
		t.Fatalf("switched during an analysis (error %v)", err)
	case <-time.After(2 * vlmProgressInterval):
	}
	if name, _ := a.store.GetConfig(vlm.ConfigKeyModelName); name != entry.Name {
		t.Errorf("saved model while waiting = %q, want %q", name, entry.Name)
	}

	running.Store(false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !a.manager.HasProvider() {
		t.Error("model not in use after the analysis ended")
	}
}

func TestInstallableVLMModel(t *testing.T) {
	for _, preferred := range []string{"mlx", "llamacpp"} {
		entry, err := installableVLMModel(testVLMModel, preferred)
		if err != nil || !entry.Available || entry.Backend != "llamacpp" {
			t.Errorf("preferring %s: %+v, %v", preferred, entry, err)
		}
	}
	if _, err := installableVLMModel("unknown", "llamacpp"); err == nil {
		t.Error("unknown model should be an error")
	}
}

// TestImagePath verifies that the engine gets a small JPEG, not the original.
func TestImagePath(t *testing.T) {
	a, _ := newTestEngine(t)
	photo := filepath.Join(t.TempDir(), "photo.png")
	if err := imaging.Save(imaging.New(1200, 800, color.White), photo); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImagePath(photo); err == nil {
		t.Error("expected an error without a thumbnail cache")
	}

	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbs = func() *cullImage.ThumbCache { return cache }
	path, err := a.ImagePath(photo)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || format != "jpeg" || cfg.Width != 300 {
		t.Errorf("image = %s %dx%d, %v, want a 300px wide JPEG", format, cfg.Width, cfg.Height, err)
	}
	if _, err := a.ImagePath(photo + ".missing"); err == nil {
		t.Error("expected an error for a missing photo")
	}
}

func TestCloseEndsEngineEvents(t *testing.T) {
	e, _ := newTestEngine(t)
	sent := make(chan string, 1)
	e.work.SetEmitter(func(name string, _ ...any) { sent <- name })
	events := make(chan vlm.ManagerEvent, 1)
	e.forward(events)

	events <- vlm.ManagerEvent{}
	require.Equal(t, "vlm:state-change", <-sent)
	e.Close(t.Context())
	_, open := <-events
	require.False(t, open, "the goroutine would wait for ever")
}
