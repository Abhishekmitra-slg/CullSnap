package app

import (
	"context"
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

func TestScanDirectoryTagsEventsWithTheScanID(t *testing.T) {
	a := &App{}
	dir := scanFolder(t, scanBatchSize+1)

	var names []string
	var enriched []string
	first, err := a.scanDirectory(dir, "scan-1", func(name string, data any) {
		names = append(names, name)
		switch event := data.(type) {
		case scanBatchEvent:
			assert.Equal(t, "scan-1", event.ScanID)
			assert.Len(t, event.Photos, 2)
		case scanCompleteEvent:
			assert.Equal(t, scanCompleteEvent{ScanID: "scan-1", Total: scanBatchSize + 2}, event)
		}
	}, func(paths []string) { enriched = paths })

	require.NoError(t, err)
	assert.Len(t, first, scanBatchSize)
	assert.Equal(t, []string{"scan-batch", "scan-complete"}, names)
	assert.Equal(t, []string{filepath.Join(dir, "z.mp4")}, enriched)
}

// A second folder opened during a long scan must silence the first scan.
func TestScanDirectoryIsCancelledByTheNextScan(t *testing.T) {
	a := &App{}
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
