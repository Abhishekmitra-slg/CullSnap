package app

import (
	"context"
	"cullsnap/internal/export"
	"cullsnap/internal/exporting"
	"cullsnap/internal/model"
	"cullsnap/internal/paths"
	"cullsnap/internal/vlm"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRunningApp returns an app in the state that Startup leaves, with the events that
// it sends to the window.
func newRunningApp(t *testing.T) (a *App, events func() []string) {
	t.Helper()
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a = NewApp(store)
	a.work.Start(t.Context(), nil)
	// Work that outlives the test, such as the report of AI use, would still read the
	// database when it is closed and removed. Windows can't remove an open file.
	t.Cleanup(func() {
		a.work.Cancel()
		a.work.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if !a.work.Wait(ctx) {
			t.Error("background work did not stop")
		}
	})

	var mu sync.Mutex
	var sent []string
	a.work.SetEmitter(func(name string, _ ...any) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, name)
	})
	return a, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}
}

// within fails the test if fn does not return in time.
func within(t *testing.T, limit time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s took longer than %s", what, limit)
	}
}

func TestShutdownStopsBackgroundWork(t *testing.T) {
	a, _ := newRunningApp(t)
	var ended atomic.Bool
	started := make(chan struct{})
	a.runInBackground("test", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // writes its last result
		ended.Store(true)
	}, nil)
	<-started

	within(t, 5*time.Second, "Shutdown", a.Shutdown)
	if !ended.Load() {
		t.Error("Shutdown returned while work could still use the database")
	}
	if a.runInBackground("late", func(context.Context) { t.Error("work started after Shutdown") }, nil) {
		t.Error("work was accepted after Shutdown")
	}
	if _, _, err := a.begin("late"); !errors.Is(err, errShuttingDown) {
		t.Errorf("begin after Shutdown = %v, want errShuttingDown", err)
	}
}

func TestShutdownWaitsForCalls(t *testing.T) {
	a, _ := newRunningApp(t)
	var ended atomic.Bool
	started := make(chan struct{})
	go func() {
		var err error
		ctx, end, beginErr := a.begin("call")
		if beginErr != nil {
			t.Error(beginErr)
			return
		}
		defer end(&err)
		defer ended.Store(true)
		close(started)
		<-ctx.Done()
	}()
	<-started
	within(t, 5*time.Second, "Shutdown", a.Shutdown)
	if !ended.Load() {
		t.Error("Shutdown returned before the call did")
	}
}

func TestPanicBecomesError(t *testing.T) {
	a, _ := newRunningApp(t)
	call := func() (err error) {
		_, end, err := a.begin("call")
		if err != nil {
			return err
		}
		defer end(&err)
		panic("broken photo")
	}
	if err := call(); err == nil {
		t.Error("the window got no error, so it would wait forever")
	}

	reported := make(chan error, 1)
	a.runInBackground("task", func(context.Context) { panic("broken photo") }, func(err error) { reported <- err })
	within(t, 5*time.Second, "reporting the panic", func() {
		if err := <-reported; err == nil {
			t.Error("the panic was reported without an error")
		}
	})
	within(t, 5*time.Second, "Shutdown after panics", a.Shutdown)
}

func TestCallsWaitForStartup(t *testing.T) {
	tests := []struct {
		name    string
		failure error
	}{
		{name: "started"},
		{name: "failed", failure: errStartupFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := newRunningApp(t)
			HoldUntilStarted(a)
			answered := make(chan error, 1)
			go func() {
				_, err := a.GetAIScoringStatus()
				answered <- err
			}()
			select {
			case err := <-answered:
				t.Fatalf("answered %v before startup was over", err)
			case <-time.After(50 * time.Millisecond):
			}
			a.work.Started(tt.failure)
			within(t, 5*time.Second, "the answer", func() {
				if err := <-answered; !errors.Is(err, tt.failure) {
					t.Errorf("error = %v, want %v", err, tt.failure)
				}
			})
		})
	}
}

// The race detector finds unsynchronised access here.
func TestSettingsChangeWhileWorkRuns(t *testing.T) {
	a, _ := newRunningApp(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				if cfg := a.config(); cfg.ThumbnailWorkers < 1 || cfg.ScannerWorkers < 1 || cfg.CacheDir == "" {
					t.Errorf("unusable settings: %+v", cfg)
				}
				if _, err := a.GetAIScoringStatus(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Go(func() {
		for i := range 5 {
			if err := a.SetAIScoringEnabled(i%2 == 0); err != nil {
				t.Error(err)
			}
		}
	})
	for range 5 {
		if err := a.SaveAppConfig(AppConfig{}); err != nil {
			t.Error(err)
		}
	}
	wg.Wait()
}

func TestAIScoringSwitchReachesSettings(t *testing.T) {
	a, _ := newRunningApp(t)
	a.settings.current.Store(&AppConfig{})
	if err := a.SetAIScoringEnabled(true); err != nil {
		t.Fatal(err)
	}
	cfg, err := a.GetAppConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AIScoringEnabled {
		t.Error("the settings window still shows AI scoring as off, and saving it would turn it off")
	}
}

func TestSettingsThatCannotBeSaved(t *testing.T) {
	a, _ := newRunningApp(t)
	before := a.config().MaxConnections
	if err := a.store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveAppConfig(AppConfig{MaxConnections: 42}); err == nil {
		t.Error("the user is not told that the settings are lost")
	}
	if got := a.config().MaxConnections; got != before {
		t.Errorf("MaxConnections in use = %d, although it was not saved", got)
	}
}

func TestNewFolderStopsPreviousThumbnails(t *testing.T) {
	a, _ := newRunningApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	a.replacePreload(cancel)
	if _, err := a.ScanDirectory(t.TempDir(), "scan"); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Error("thumbnails of the previous folder still run")
	}
}

func TestNoEventsAfterShutdown(t *testing.T) {
	a, events := newRunningApp(t)
	a.emit("before")
	a.Shutdown()
	a.emit("after")
	if got := events(); len(got) != 1 || got[0] != "before" {
		t.Errorf("events = %v, want only the one before Shutdown", got)
	}
}

func TestExportStopsAtShutdown(t *testing.T) {
	photo := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(photo, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dest := filepath.Join(t.TempDir(), "out")
	if _, err := export.Shots(ctx, []model.Photo{{Path: photo}}, dest, export.DefaultOptions(), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != 0 {
		t.Errorf("left behind: %v, %v", entries, err)
	}
}

// Files that were exported before the export was cut short must not look unexported
// afterwards.
func TestShortenedExportIsRecorded(t *testing.T) {
	tests := []struct {
		name    string
		cut     func(a *App)
		stopped bool
		wantErr error
	}{
		{name: "app quits", cut: func(a *App) { a.work.Cancel() }, wantErr: context.Canceled},
		{name: "user stops the job", cut: func(a *App) {
			for _, job := range a.GetJobs() {
				a.StopJob(job.ID)
			}
		}, stopped: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := newRunningApp(t)
			src := t.TempDir()
			var photos []model.Photo
			for _, name := range []string{"a.jpg", "b.jpg"} {
				photo := filepath.Join(src, name)
				require.NoError(t, os.WriteFile(photo, []byte("x"), 0o600))
				photos = append(photos, model.Photo{Path: photo})
			}
			a.work.SetEmitter(func(name string, data ...any) {
				if name != exporting.ProgressEvent {
					return
				}
				if progress, ok := data[0].(model.ExportProgress); ok && progress.Photos == 1 {
					tt.cut(a)
				}
			})

			result, err := a.ExportPhotos(photos, t.TempDir(), "out", testExportOptions)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.stopped, result.Stopped)
			assert.Equal(t, []string{photos[0].Path}, result.Exported)
			exported, err := a.store.GetExportedInDirectory(src)
			require.NoError(t, err)
			assert.True(t, exported[photos[0].Path])
			assert.Len(t, exported, 1)
		})
	}
}

// An engine that is left running holds gigabytes of memory after the app has ended.
func TestShutdownStopsTheEngine(t *testing.T) {
	a, _ := newRunningApp(t)
	manager := vlm.NewManager(vlm.DefaultManagerConfig(), nil)
	manager.SetProvider(&fakeDescriber{})
	a.engine.Use(manager, vlm.HardwareProfile{})
	require.NoError(t, a.StartVLMEngine())

	within(t, 5*time.Second, "Shutdown", a.Shutdown)

	assert.Equal(t, vlm.StateOff, manager.State())
	assert.Error(t, manager.EnsureRunning(t.Context()), "a closed engine must not start again")
}

// The model files must not change under an analysis that may be using them.
func TestModelStaysWhileAnAnalysisRuns(t *testing.T) {
	a := newVLMTestApp(t)
	a.Paths = paths.Layout{Runtime: t.TempDir()}
	a.analysesRunning.Add(1)

	assert.ErrorContains(t, a.DeleteVLMModel(), "an AI analysis is still running")
}
