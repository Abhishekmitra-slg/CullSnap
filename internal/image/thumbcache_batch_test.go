package image

import (
	"context"
	"cullsnap/internal/logger"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type batchItem = struct {
	Path    string
	ModTime time.Time
}

func TestGenerateBatch_PanicFailsOnlyThatItem(t *testing.T) {
	logger.Init(os.DevNull)
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	tc.generate = func(path string, _ time.Time) (string, error) {
		if path == "broken.jpg" {
			panic("broken photo")
		}
		return "thumb-of-" + path, nil
	}

	var mu sync.Mutex
	var most int
	got := tc.GenerateBatch(context.Background(),
		[]batchItem{{Path: "broken.jpg"}, {Path: "a.jpg"}, {Path: "b.jpg"}}, 1,
		func(completed, _ int) {
			mu.Lock()
			defer mu.Unlock()
			most = max(most, completed)
		})

	if len(got) != 2 || got["a.jpg"] == "" || got["b.jpg"] == "" {
		t.Errorf("thumbnails = %v, want those of a.jpg and b.jpg", got)
	}
	if most != 3 {
		t.Errorf("progress reached %d of 3", most)
	}
}

func TestGenerateThumbnail_VideoTemporaryNamesDiffer(t *testing.T) {
	logger.Init(os.DevNull)
	tc, err := NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}

	original := extractVideoThumbnail
	t.Cleanup(func() { extractVideoThumbnail = original })
	var both sync.WaitGroup
	both.Add(2)
	names := make(chan string, 2)
	extractVideoThumbnail = func(_, outPath string) error {
		names <- outPath
		both.Done()
		both.Wait() // both runs are now writing
		return os.WriteFile(outPath, []byte("jpeg"), 0o600)
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			// The second rename can fail on Windows while the first is in progress.
			_, _ = tc.GenerateThumbnail("clip.mp4", time.Unix(1, 0))
		})
	}
	wg.Wait()

	first, second := <-names, <-names
	if first == second {
		t.Errorf("both runs wrote to %s", filepath.Base(first))
	}
	if filepath.Dir(first) != tc.CacheDir() {
		t.Errorf("temporary file %s is not in the cache folder", first)
	}
	left, err := filepath.Glob(filepath.Join(tc.CacheDir(), "*.tmp"))
	if err != nil || len(left) != 0 {
		t.Errorf("temporary files left: %v %v", left, err)
	}
}
