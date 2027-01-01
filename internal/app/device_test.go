package app

import (
	"context"
	"cullsnap/internal/paths"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// newImportsApp returns an App whose folders are all below a temporary one.
func newImportsApp(t *testing.T) (*App, string) {
	t.Helper()
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	root := t.TempDir()
	a := NewApp(store)
	a.ctx = context.Background()
	a.Paths = paths.Layout{
		Config:   filepath.Join(root, "config"),
		Cache:    filepath.Join(root, "cache"),
		Runtime:  filepath.Join(root, "runtime"),
		Pictures: filepath.Join(root, "Pictures"),
	}
	a.settings.current.Store(&AppConfig{CacheDir: a.Paths.Thumbs()})

	// The folders are the ones above. The redirect of TestMain would only stop
	// the move of earlier imports, which leaves redirected data alone.
	t.Setenv(paths.DataDirEnv, "")

	// The system temp folder is refused, and the test folders are inside it.
	temp := filepath.Join(root, "temp")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		t.Setenv(name, "")
	}
	return a, root
}

func changeConfig(a *App, change func(cfg *AppConfig)) {
	cfg := *a.config()
	change(&cfg)
	a.settings.current.Store(&cfg)
}

func makeDir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(parts...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func wantMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s exists or cannot be checked: %v", path, err)
	}
}

func TestImportFromDevice_MissingChosenFolder(t *testing.T) {
	a, root := newImportsApp(t)
	chosen := filepath.Join(root, "unplugged", "photos")
	changeConfig(a, func(cfg *AppConfig) { cfg.ImportsDir = chosen })

	_, count, err := a.importFromDevice(t.Context(), "serial")
	want := "The imports folder " + chosen + " is not available. Connect its drive or choose another one in Settings."
	if err == nil || err.Error() != want || count != 0 {
		t.Errorf("importFromDevice = %d, %v; want %q", count, err, want)
	}
	wantMissing(t, filepath.Join(root, "unplugged"))
	wantMissing(t, a.Paths.DefaultImports())
}

func TestPrepareImportsDir_CreatesTheDefault(t *testing.T) {
	a, _ := newImportsApp(t)

	dir, err := a.prepareImportsDir("serial")
	if err != nil || dir != a.Paths.DefaultImports() {
		t.Fatalf("prepareImportsDir = %q, %v", dir, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("default folder = %v, %v; want it empty", entries, err)
	}
}

func TestPrepareImportsDir_DeviceCheckComesFirst(t *testing.T) {
	a, _ := newImportsApp(t)
	previous := checkImportTarget
	t.Cleanup(func() { checkImportTarget = previous })
	refused := errors.New("on the device")
	checkImportTarget = func(string, string) error { return refused }

	if _, err := a.prepareImportsDir("serial"); !errors.Is(err, refused) {
		t.Errorf("err = %v, want %v", err, refused)
	}
	wantMissing(t, a.Paths.Pictures)
}

func TestImportsFolderBusy(t *testing.T) {
	a, root := newImportsApp(t)
	a.importsMu.Lock()
	defer a.importsMu.Unlock()

	_, _, importErr := a.importFromDevice(t.Context(), "serial")
	_, chooseErr := a.useImportsFolder(makeDir(t, root, "photos"))
	_, defaultErr := a.UseDefaultImportsFolder()
	for _, err := range []error{importErr, chooseErr, defaultErr} {
		if !errors.Is(err, errImportsBusy) {
			t.Errorf("err = %v, want errImportsBusy", err)
		}
	}
	if a.config().ImportsDir != "" {
		t.Errorf("ImportsDir = %q, want it unchanged", a.config().ImportsDir)
	}
}

func TestUseImportsFolder_Refused(t *testing.T) {
	a, root := newImportsApp(t)
	changeConfig(a, func(cfg *AppConfig) { cfg.CacheDir = filepath.Join(root, "own-cache") })
	for _, dir := range []string{a.Paths.Config, a.Paths.Cache, a.Paths.Runtime, a.config().CacheDir, os.TempDir()} {
		if _, err := a.useImportsFolder(makeDir(t, dir, "photos")); err == nil {
			t.Errorf("useImportsFolder accepted a folder in %s", dir)
		}
	}
	if a.config().ImportsDir != "" {
		t.Errorf("ImportsDir = %q, want it unchanged", a.config().ImportsDir)
	}
}

func TestImportsDirSetting(t *testing.T) {
	a, root := newImportsApp(t)
	parent := makeDir(t, root, "photos")
	makeDir(t, parent, "holiday") // the user's own, not an import
	chosen := filepath.Join(parent, paths.ImportsDirName)

	wantDir := func(step, want string) {
		t.Helper()
		dir, isDefault, err := a.importsDir()
		wantDefault := want == ""
		if wantDefault {
			want = a.Paths.DefaultImports()
		}
		if err != nil || dir != want || isDefault != wantDefault {
			t.Errorf("%s: importsDir = %q, %v, %v; want %q", step, dir, isDefault, err, want)
		}
	}
	wantStored := func(step, want string) {
		t.Helper()
		if got, err := a.store.GetConfig(importsDirKey); err != nil || got != want {
			t.Errorf("%s: stored = %q, %v; want %q", step, got, err, want)
		}
	}

	// Choosing the parent creates the folder, and choosing the folder itself uses it.
	for _, dir := range []string{parent, chosen} {
		status, err := a.useImportsFolder(dir)
		if err != nil || status.Dir != chosen || status.IsDefault || len(status.DeviceStats) != 0 {
			t.Fatalf("useImportsFolder(%q) = %+v, %v", dir, status, err)
		}
	}
	wantStored("choose", chosen)

	if status, err := a.useImportsFolder(""); err != nil || status.Dir != chosen {
		t.Errorf("cancelled dialog = %+v, %v", status, err)
	}

	// The window saves its copy of the config, made before the folder changed.
	if err := a.SaveAppConfig(AppConfig{CacheDir: a.config().CacheDir, ImportsDir: "stale"}); err != nil {
		t.Fatal(err)
	}
	wantDir("save", chosen)
	wantStored("save", chosen)

	if cfg, err := a.ResetAppConfig(); err != nil || cfg.ImportsDir != chosen {
		t.Fatalf("ResetAppConfig = %+v, %v", cfg, err)
	}
	wantStored("reset", chosen)

	a.settings.current.Store(a.loadOrInitConfig(""))
	wantDir("restart", chosen)

	if err := a.store.SetConfig("maxConnections", ""); err != nil {
		t.Fatal(err)
	}
	a.settings.current.Store(a.loadOrInitConfig(""))
	wantDir("first-run branch", chosen)

	if status, err := a.UseDefaultImportsFolder(); err != nil || !status.IsDefault {
		t.Fatalf("UseDefaultImportsFolder = %+v, %v", status, err)
	}
	wantStored("default", "")
	wantDir("default", "")
}

func TestGetImportsStatus(t *testing.T) {
	tests := []struct {
		name        string
		chosen      bool
		missing     bool
		isFile      bool
		synced      bool
		files       map[string]string // path below the imports folder -> content
		wantProblem bool
		wantTotal   int64
		wantStats   map[string]int64
	}{
		{name: "missing default folder", missing: true, wantStats: map[string]int64{}},
		{name: "missing chosen folder", chosen: true, missing: true, wantProblem: true, wantStats: map[string]int64{}},
		{name: "a file", chosen: true, isFile: true, wantProblem: true, wantStats: map[string]int64{}},
		{name: "synced and empty", synced: true, wantStats: map[string]int64{}},
		{
			name:   "two devices with nested files",
			chosen: true,
			files: map[string]string{
				"phone/a.jpg":             "12345",
				"phone/2024/01/b.heic":    "123",
				"camera/DCIM/100/c.cr3":   "1234567",
				"camera/DCIM/101/d.mov":   "12",
				"loose-file-to-skip.json": "ignored",
			},
			wantTotal: 17,
			wantStats: map[string]int64{"phone": 8, "camera": 9},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, root := newImportsApp(t)
			dir := a.Paths.DefaultImports()
			if tt.chosen {
				dir = filepath.Join(root, "photos")
				changeConfig(a, func(cfg *AppConfig) { cfg.ImportsDir = dir })
			}
			switch {
			case tt.isFile:
				if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			case !tt.missing:
				makeDir(t, dir)
			}
			for name, content := range tt.files {
				path := filepath.Join(dir, filepath.FromSlash(name))
				makeDir(t, filepath.Dir(path))
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			wantSync := ""
			if tt.synced {
				t.Setenv("OneDrive", root)
				wantSync = "OneDrive"
			}

			got, err := a.GetImportsStatus()
			if err != nil {
				t.Fatalf("GetImportsStatus: %v", err)
			}
			if got.Dir != dir || got.IsDefault == tt.chosen || got.SyncProvider != wantSync {
				t.Errorf("status = %+v", got)
			}
			if got.Exists != (!tt.missing && !tt.isFile) || (got.Problem != "") != tt.wantProblem {
				t.Errorf("Exists = %v, Problem = %q", got.Exists, got.Problem)
			}
			if got.TotalBytes != tt.wantTotal || !maps.Equal(got.DeviceStats, tt.wantStats) {
				t.Errorf("TotalBytes = %d, DeviceStats = %v", got.TotalBytes, got.DeviceStats)
			}
			wantPaths := map[string]string{}
			for serial := range tt.wantStats {
				wantPaths[serial] = filepath.Join(dir, serial)
			}
			if !maps.Equal(got.DevicePaths, wantPaths) {
				t.Errorf("DevicePaths = %v, want %v", got.DevicePaths, wantPaths)
			}
			if tt.missing {
				wantMissing(t, dir)
			}
		})
	}
}

func TestGetImportsStatus_EarlierImports(t *testing.T) {
	a, root := newImportsApp(t)
	changeConfig(a, func(cfg *AppConfig) { cfg.CacheDir = filepath.Join(root, "own-cache") })
	own := filepath.Join(a.config().CacheDir, "imports")
	standard := filepath.Join(a.Paths.Thumbs(), "imports")

	want := func(step string, dirs ...string) {
		t.Helper()
		status, err := a.GetImportsStatus()
		if err != nil || !slices.Equal(status.EarlierDirs, dirs) || status.TotalBytes != 0 {
			t.Errorf("%s: status = %+v, %v; want EarlierDirs %v", step, status, err, dirs)
		}
	}
	write := func(path string) {
		t.Helper()
		makeDir(t, filepath.Dir(path))
		if err := os.WriteFile(path, []byte("photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want("no folders")
	makeDir(t, own, "phone", "2024")
	write(filepath.Join(own, "gphoto2 staging", "unfinished.jpg"))
	want("empty device folder and an unfinished download")
	write(filepath.Join(standard, "phone", "2024", "a.jpg"))
	want("standard cache folder", standard)
	write(filepath.Join(own, "camera", "b.jpg"))
	want("both cache folders", own, standard)

	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.Rename(own, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, own); err != nil {
		t.Skipf("cannot create links here: %v", err)
	}
	want("a link to the photos", own, standard)
}

func TestUseImportsFolder_LinkToRefusedFolder(t *testing.T) {
	a, root := newImportsApp(t)
	parent := makeDir(t, root, "photos")
	inCache := makeDir(t, a.Paths.Cache, "imports")
	if err := os.Symlink(inCache, filepath.Join(parent, paths.ImportsDirName)); err != nil {
		t.Skipf("cannot create links here: %v", err)
	}
	if _, err := a.useImportsFolder(parent); err == nil {
		t.Error("useImportsFolder accepted a link into the cache")
	}
	if a.config().ImportsDir != "" {
		t.Errorf("ImportsDir = %q, want it unchanged", a.config().ImportsDir)
	}
}

func TestOpenImageCaptureMakesTheFolderToPick(t *testing.T) {
	a, _ := newImportsApp(t)
	opened := 0
	original := openImageCapture
	openImageCapture = func(context.Context) error { opened++; return nil }
	t.Cleanup(func() { openImageCapture = original })
	var allowed string
	a.OnAllowDir = func(dir string) { allowed = dir }

	if err := a.OpenImageCapture("P1"); err != nil {
		t.Fatalf("OpenImageCapture: %v", err)
	}

	want := a.Paths.DefaultImports()
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("imports folder was not made: %v", err)
	}
	if opened != 1 || allowed != want {
		t.Errorf("opened %d times, allowed %q, want once and %q", opened, allowed, want)
	}
}
