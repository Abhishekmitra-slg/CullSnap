package cloudsource

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/netguard"
	"cullsnap/internal/storage"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type panickingSource struct {
	CloudSource
	items []RemoteMedia
}

func (s panickingSource) ID() string                 { return "test" }
func (s panickingSource) IsSequentialDownload() bool { return true }

func (s panickingSource) ListMediaInAlbum(context.Context, string) ([]RemoteMedia, error) {
	return s.items, nil
}

func (s panickingSource) Download(_ context.Context, m RemoteMedia, path string, _ func(int64, int64)) error {
	if m.ID == "broken" {
		panic("broken download")
	}
	return os.WriteFile(path, []byte("photo"), 0o600)
}

func TestMirrorAlbum_PanicFailsOnlyThatItem(t *testing.T) {
	logger.Init(os.DevNull)
	dir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mm := NewMirrorManager(filepath.Join(dir, "cloud"), store, 1024, 1)
	source := panickingSource{items: []RemoteMedia{
		{ID: "broken", Filename: "broken.jpg"}, {ID: "a", Filename: "a.jpg"}, {ID: "b", Filename: "b.jpg"},
	}}

	var last int
	result, err := mm.MirrorAlbum(t.Context(), source, Album{ID: "album"}, func(done, _ int, _ string) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if result.Succeeded != 2 || result.Failed != 1 || len(result.Errors) != 1 || result.Errors[0].MediaID != "broken" {
		t.Errorf("result = %+v, want two successes and the broken item failed", result)
	}
	if last != 3 {
		t.Errorf("progress reached %d of 3", last)
	}
}

func TestClassifyDownloadError_Stalled(t *testing.T) {
	err := fmt.Errorf("drive: copy failed: %w", netguard.ErrStalled)
	if got := classifyDownloadError(err); got != "timeout" {
		t.Errorf("reason = %q, want timeout", got)
	}
}
