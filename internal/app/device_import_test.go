package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

type importRun struct {
	app     *App
	events  []string
	data    map[string]any // of the last event
	allowed []string
}

func newImportRun(t *testing.T) *importRun {
	t.Helper()
	a, _ := newImportsApp(t)
	run := &importRun{app: a}
	a.work.SetEmitter(func(name string, data ...any) {
		run.events = append(run.events, name)
		run.data, _ = data[0].(map[string]interface{})
	})
	a.OnAllowDir = func(dir string) { run.allowed = append(run.allowed, dir) }
	return run
}

func (r *importRun) start(serial string) (string, error) {
	r.events, r.allowed, r.data = nil, nil, nil
	return r.app.ImportFromDevice(serial)
}

// fakeImport replaces the import from a device with do, which returns how many
// photos were imported.
func fakeImport(t *testing.T, do func(ctx context.Context) (int, error)) {
	t.Helper()
	previous := importDevice
	t.Cleanup(func() { importDevice = previous })
	importDevice = func(ctx context.Context, serial, baseDir, _ string) (string, int, error) {
		count, err := do(ctx)
		return filepath.Join(baseDir, serial), count, err
	}
}

func (r *importRun) want(t *testing.T, event string, count int, allowed bool) {
	t.Helper()
	dir := filepath.Join(r.app.Paths.DefaultImports(), "S1")
	var events []string
	if event != "" {
		events = []string{event}
	}
	if !slices.Equal(r.events, events) {
		t.Fatalf("events = %v, want %v", r.events, events)
	}
	if event != "" && (r.data["serial"] != "S1" || r.data["count"] != count || r.data["path"] != dir) {
		t.Errorf("event data = %v, want %d photos in %s", r.data, count, dir)
	}
	want := []string(nil)
	if allowed {
		want = []string{dir}
	}
	if !slices.Equal(r.allowed, want) {
		t.Errorf("allowed = %v, want %v", r.allowed, want)
	}
}

func TestImportFromDevice_Reports(t *testing.T) {
	// cancelled is what a device import returns when it was stopped.
	cancelled := func(ctx context.Context) error { return fmt.Errorf("device: stopped: %w", ctx.Err()) }
	tests := []struct {
		name    string
		during  func(t *testing.T, a *App, quit context.CancelFunc, ctx context.Context) error
		count   int
		event   string
		allowed bool
		wantErr bool
	}{
		{
			name: "cancelled",
			during: func(t *testing.T, a *App, _ context.CancelFunc, ctx context.Context) error {
				if err := a.CancelImport("S1"); err != nil {
					t.Error(err)
				}
				return cancelled(ctx)
			},
			count: 12, event: "device-import-cancelled", allowed: true,
		},
		{
			name: "cancelled before the first photo",
			during: func(_ *testing.T, a *App, _ context.CancelFunc, ctx context.Context) error {
				_ = a.CancelImport("S1")
				return cancelled(ctx)
			},
			event: "device-import-cancelled",
		},
		{
			name: "finished anyway",
			during: func(_ *testing.T, a *App, _ context.CancelFunc, _ context.Context) error {
				return a.CancelImport("S1")
			},
			count: 3, event: "device-import-complete", allowed: true,
		},
		{
			name: "app is closing, so no window is left to tell",
			during: func(_ *testing.T, _ *App, quit context.CancelFunc, ctx context.Context) error {
				quit()
				return cancelled(ctx)
			},
			count: 2, allowed: true, wantErr: true,
		},
		{
			name: "cancel for another device",
			during: func(t *testing.T, a *App, _ context.CancelFunc, ctx context.Context) error {
				if err := a.CancelImport("S2"); err != nil || ctx.Err() != nil {
					t.Errorf("CancelImport = %v, context = %v; want the import to go on", err, ctx.Err())
				}
				return errors.New("card removed")
			},
			event: "device-import-error", wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := newImportRun(t)
			appCtx, quit := context.WithCancel(context.Background())
			defer quit()
			run.app.work.Start(appCtx, nil)
			fakeImport(t, func(ctx context.Context) (int, error) {
				return tt.count, tt.during(t, run.app, quit, ctx)
			})

			dir, err := run.start("S1")
			if (err != nil) != tt.wantErr || dir != filepath.Join(run.app.Paths.DefaultImports(), "S1") {
				t.Errorf("ImportFromDevice = %q, %v; want error %v", dir, err, tt.wantErr)
			}
			run.want(t, tt.event, tt.count, tt.allowed)
		})
	}
}

func TestCancelImport_AndImportAgain(t *testing.T) {
	run := newImportRun(t)
	// Nothing is running, also before the first import.
	if err := run.app.CancelImport("S1"); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	fakeImport(t, func(ctx context.Context) (int, error) {
		close(started)
		<-ctx.Done()
		return 1, ctx.Err()
	})
	done := make(chan error)
	go func() {
		_, err := run.start("S1")
		done <- err
	}()
	<-started
	if err := run.app.CancelImport("S1"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	run.want(t, "device-import-cancelled", 1, true)

	if err := run.app.CancelImport("S1"); err != nil {
		t.Fatal(err)
	}
	fakeImport(t, func(ctx context.Context) (int, error) { return 2, ctx.Err() })
	if _, err := run.start("S1"); err != nil {
		t.Fatal(err)
	}
	run.want(t, "device-import-complete", 2, true)
}

// The import can be cancelled while it still prepares the imports folder.
func TestCancelImport_BeforeTheDeviceIsUsed(t *testing.T) {
	run := newImportRun(t)
	previous := checkImportTarget
	t.Cleanup(func() { checkImportTarget = previous })
	checkImportTarget = func(string, string) error { return run.app.CancelImport("S1") }
	previousImport := importDevice
	t.Cleanup(func() { importDevice = previousImport })
	importDevice = func(context.Context, string, string, string) (string, int, error) {
		t.Error("the device was used after a cancel")
		return "", 0, nil
	}
	if _, err := run.start("S1"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(run.events, []string{"device-import-cancelled"}) || run.data["count"] != 0 {
		t.Errorf("events = %v %v, want a cancel without photos", run.events, run.data)
	}
}
