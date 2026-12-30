package cloudsource

import (
	"context"
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"testing"
)

func TestMirrorManager_EnsureMirrorDir(t *testing.T) {
	base := t.TempDir()
	mm := NewMirrorManager(base, nil, 1024, 4)
	dir, err := mm.EnsureMirrorDir("provider1", "album1")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("expected directory, got file")
	}
}

func TestMirrorManager_EnsureMirrorDir_Idempotent(t *testing.T) {
	base := t.TempDir()
	mm := NewMirrorManager(base, nil, 1024, 4)

	dir1, err := mm.EnsureMirrorDir("p", "a")
	if err != nil {
		t.Fatal(err)
	}
	dir2, err := mm.EnsureMirrorDir("p", "a")
	if err != nil {
		t.Fatal(err)
	}
	if dir1 != dir2 {
		t.Errorf("expected same dir, got %q and %q", dir1, dir2)
	}
}

func TestMirrorManager_ClearMirror(t *testing.T) {
	base := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mm := NewMirrorManager(base, store, 1024, 4)

	if err := mm.ClearMirror("nonexistent", "album"); err != nil {
		t.Errorf("clearing a mirror that does not exist: %v", err)
	}

	dir, other := mm.MirrorPath("provider", "album"), mm.MirrorPath("provider", "other")
	for album, d := range map[string]string{"album": dir, "other": other} {
		if err := store.SaveCloudMirror("provider", album, "Title", d); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "photo.jpg"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := mm.ClearMirror("provider", "album"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("expected the mirror to be gone, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, "photo.jpg")); err != nil {
		t.Errorf("another album was touched: %v", err)
	}
	mirrors, err := store.ListCloudMirrors()
	if err != nil {
		t.Fatal(err)
	}
	if len(mirrors) != 1 || mirrors[0].AlbumID != "other" {
		t.Errorf("expected only the record of the other album to stay, got %+v", mirrors)
	}
}

func TestDiskUsage_WithFiles(t *testing.T) {
	base := t.TempDir()
	mm := &MirrorManager{baseDir: base}

	// Create files in subdirectory
	subdir := filepath.Join(base, "sub")
	if err := os.MkdirAll(subdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "a.txt"), make([]byte, 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "b.txt"), make([]byte, 2000), 0o600); err != nil {
		t.Fatal(err)
	}

	usage, err := mm.DiskUsage()
	if err != nil {
		t.Fatal(err)
	}
	if usage < 3000 {
		t.Errorf("expected at least 3000 bytes, got %d", usage)
	}
}

func TestDiskUsage_NonExistentDir(t *testing.T) {
	mm := &MirrorManager{baseDir: "/nonexistent/path/does/not/exist"}
	usage, err := mm.DiskUsage()
	// filepath.Walk on non-existent dir returns an error
	_ = err
	if usage != 0 {
		t.Errorf("expected 0 bytes for non-existent dir, got %d", usage)
	}
}

func TestNewMirrorManager_DefaultWorkers(t *testing.T) {
	mm := NewMirrorManager("/tmp/test", nil, 100, 0)
	if mm.workers != 4 {
		t.Errorf("workers = %d, want 4 (default)", mm.workers)
	}
}

func TestNewMirrorManager_CustomWorkers(t *testing.T) {
	mm := NewMirrorManager("/tmp/test", nil, 100, 8)
	if mm.workers != 8 {
		t.Errorf("workers = %d, want 8", mm.workers)
	}
}

func TestNewMirrorManager_NegativeWorkers(t *testing.T) {
	mm := NewMirrorManager("/tmp/test", nil, 100, -1)
	if mm.workers != 4 {
		t.Errorf("workers = %d, want 4 (default for negative)", mm.workers)
	}
}

func TestMirrorPath_Consistent(t *testing.T) {
	mm := &MirrorManager{baseDir: "/cache/cloud"}
	p1 := mm.MirrorPath("provider", "album")
	p2 := mm.MirrorPath("provider", "album")
	if p1 != p2 {
		t.Errorf("MirrorPath not consistent: %q vs %q", p1, p2)
	}
}

func TestMirrorPath_DifferentAlbums(t *testing.T) {
	mm := &MirrorManager{baseDir: "/cache/cloud"}
	p1 := mm.MirrorPath("provider", "album1")
	p2 := mm.MirrorPath("provider", "album2")
	if p1 == p2 {
		t.Error("different albums should have different paths")
	}
}

type mockCloudSource struct{}

func (m *mockCloudSource) ID() string                           { return "mock" }
func (m *mockCloudSource) DisplayName() string                  { return "Mock" }
func (m *mockCloudSource) IsAvailable() bool                    { return true }
func (m *mockCloudSource) Authenticate(_ context.Context) error { return nil }
func (m *mockCloudSource) IsAuthenticated() bool                { return true }
func (m *mockCloudSource) ListAlbums(_ context.Context) ([]Album, error) {
	return nil, nil
}

func (m *mockCloudSource) ListMediaInAlbum(_ context.Context, _ string) ([]RemoteMedia, error) {
	return nil, nil
}

func (m *mockCloudSource) Download(_ context.Context, _ RemoteMedia, _ string, _ func(int64, int64)) error {
	return nil
}
func (m *mockCloudSource) Disconnect() error { return nil }

type sequentialSource struct {
	mockCloudSource
}

func (s *sequentialSource) IsSequentialDownload() bool { return true }

func TestEffectiveWorkers_Default(t *testing.T) {
	mm := NewMirrorManager(t.TempDir(), nil, 100, 4)
	src := &mockCloudSource{}
	if w := mm.effectiveWorkers(src); w != 4 {
		t.Errorf("effectiveWorkers = %d, want 4", w)
	}
}

func TestEffectiveWorkers_Sequential(t *testing.T) {
	mm := NewMirrorManager(t.TempDir(), nil, 100, 4)
	src := &sequentialSource{}
	if w := mm.effectiveWorkers(src); w != 1 {
		t.Errorf("effectiveWorkers = %d, want 1", w)
	}
}
