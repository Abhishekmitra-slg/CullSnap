package app

import (
	"context"
	"cullsnap/internal/model"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scanFolder creates a folder holding count photos and one video.
func scanFolder(t *testing.T, count int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range count {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.jpg", i)), []byte("x"), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "z.mp4"), []byte("x"), 0o600))
	return dir
}

// The interface appends what the call returns to what the events delivered, so
// the two together must be the folder in order, however many batches it takes.
func TestScanDirectoryDeliversPhotosInFolderOrder(t *testing.T) {
	tests := []struct {
		name     string
		photos   int // the folder also holds one video
		returned int
		events   []string
	}{
		{name: "one batch", photos: 3, returned: 4, events: []string{"scan-complete"}},
		{name: "exactly one batch", photos: scanBatchSize - 1, events: []string{"scan-batch", "scan-complete"}},
		{name: "several batches", photos: 2 * scanBatchSize, events: []string{"scan-batch", "scan-batch", "scan-batch", "scan-complete"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := NewApp(nil)
			dir := scanFolder(t, tt.photos)

			var names, got, enriched []string
			add := func(photos []model.Photo) {
				for i := range photos {
					got = append(got, filepath.Base(photos[i].Path))
				}
			}
			returned, err := a.scanDirectory(dir, "scan-1", func(name string, data any) {
				names = append(names, name)
				switch event := data.(type) {
				case scanBatchEvent:
					assert.Equal(t, "scan-1", event.ScanID)
					add(event.Photos)
				case scanCompleteEvent:
					assert.Equal(t, scanCompleteEvent{ScanID: "scan-1", Total: tt.photos + 1}, event)
				}
			}, func(paths []string) { enriched = paths })
			require.NoError(t, err)
			assert.Len(t, returned, tt.returned)
			add(returned)

			want := make([]string, 0, tt.photos+1)
			for i := range tt.photos {
				want = append(want, fmt.Sprintf("%03d.jpg", i))
			}
			assert.Equal(t, append(want, "z.mp4"), got)
			assert.Equal(t, tt.events, names)
			assert.Equal(t, []string{filepath.Join(dir, "z.mp4")}, enriched)
		})
	}
}

// A second folder opened during a long scan must silence the first scan.
func TestScanDirectoryIsCancelledByTheNextScan(t *testing.T) {
	a := NewApp(nil)
	slow := scanFolder(t, 3*scanBatchSize)
	next := scanFolder(t, 1)

	var events []string
	var enriched int
	var nextErr error
	_, err := a.scanDirectory(slow, "old", func(name string, _ any) {
		events = append(events, name)
		_, nextErr = a.scanDirectory(next, "new", func(string, any) {}, func([]string) {})
	}, func([]string) { enriched++ })

	require.NoError(t, nextErr)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []string{"scan-batch"}, events, "nothing may follow the new scan")
	assert.Zero(t, enriched)
}
