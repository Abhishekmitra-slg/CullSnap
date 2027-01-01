package app

import (
	"cullsnap/internal/vlm"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	cullImage "cullsnap/internal/image"

	"github.com/disintegration/imaging"
)

const testVLMModel = "gemma-4-e2b-it"

func newVLMTestApp(t *testing.T) *App {
	t.Helper()
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a := NewApp(store)
	a.work.Start(t.Context(), nil)
	a.vlmManager = vlm.NewManager(vlm.DefaultManagerConfig(), nil)
	return a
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

	first := newVLMTestApp(t)
	if err := first.useVLMModel(dir, entry.Name, entry.Backend); err != nil {
		t.Fatal(err)
	}
	if err := first.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		t.Fatal(err)
	}

	restarted := newVLMTestApp(t)
	restarted.store = first.store
	restarted.restoreVLMModel(dir)
	if !restarted.vlmManager.HasProvider() {
		t.Fatal("the model was forgotten after a restart")
	}
	status := restarted.GetVLMStatus()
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
	a := newVLMTestApp(t)
	if err := a.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		t.Fatal(err)
	}

	a.restoreVLMModel(dir)
	if a.vlmManager.HasProvider() {
		t.Error("an incomplete model must not be used")
	}
	if a.GetVLMStatus().SetupIssue == "" || a.GetVLMDetailedStatus().SetupIssue == "" {
		t.Error("the user is not told that the model needs to be set up again")
	}

	// Deleting the unusable model is the way out for someone who no longer wants it.
	if err := a.deleteVLMModel(dir); err != nil {
		t.Fatal(err)
	}
	if issue := a.GetVLMStatus().SetupIssue; issue != "" {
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
	a := newVLMTestApp(t)
	a.restoreVLMModel(t.TempDir())
	if a.vlmManager.HasProvider() || a.vlmSetupIssue() != "" {
		t.Error("an app without a model should have neither a provider nor an issue")
	}
}

func TestLockVLMSetup(t *testing.T) {
	a := newVLMTestApp(t)
	a.analysesRunning.Add(1)
	if err := a.lockVLMSetup(); !errors.Is(err, errVLMAnalysisBusy) {
		t.Errorf("during an analysis: %v, want errVLMAnalysisBusy", err)
	}
	a.analysesRunning.Add(-1)
	if err := a.lockVLMSetup(); err != nil {
		t.Fatal(err)
	}
	if err := a.deleteVLMModel(t.TempDir()); !errors.Is(err, errVLMSetupBusy) {
		t.Errorf("delete during a download: %v, want errVLMSetupBusy", err)
	}
	a.vlmSetupMu.Unlock()
}

// TestActivateVLMModelWaitsForAnalysis verifies that a finished download neither
// cuts off a running analysis nor loses the choice while it waits.
func TestActivateVLMModelWaitsForAnalysis(t *testing.T) {
	dir := t.TempDir()
	entry := installTestVLMModel(t, dir)
	a := newVLMTestApp(t)
	a.analysesRunning.Add(1)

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

	a.analysesRunning.Add(-1)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !a.vlmManager.HasProvider() {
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

// TestVLMImagePath verifies that the engine gets a small JPEG, not the original.
func TestVLMImagePath(t *testing.T) {
	a := newVLMTestApp(t)
	photo := filepath.Join(t.TempDir(), "photo.png")
	if err := imaging.Save(imaging.New(1200, 800, color.White), photo); err != nil {
		t.Fatal(err)
	}
	if _, err := a.vlmImagePath(photo); err == nil {
		t.Error("expected an error without a thumbnail cache")
	}

	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbCache = cache
	path, err := a.vlmImagePath(photo)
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
	if _, err := a.vlmImagePath(photo + ".missing"); err == nil {
		t.Error("expected an error for a missing photo")
	}
}
