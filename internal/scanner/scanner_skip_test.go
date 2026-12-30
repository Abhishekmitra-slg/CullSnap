package scanner

import (
	"context"
	"cullsnap/internal/model"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFiles creates each file, and its folders, under root.
func writeFiles(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	}
}

// scanNames scans root and returns the base names found, with the summary.
func scanNames(t *testing.T, root string) ([]string, Summary) {
	t.Helper()
	var names []string
	summary, err := ScanDirectoryStreamSummary(context.Background(), root, 50, func(batch []model.Photo, _ bool) {
		for i := range batch {
			names = append(names, filepath.Base(batch[i].Path))
		}
	})
	require.NoError(t, err)
	return names, summary
}

func TestScanDirectorySkipsHiddenEntries(t *testing.T) {
	tests := []struct {
		name    string
		files   []string
		want    []string
		summary Summary
	}{
		{
			name:    "macOS companion files",
			files:   []string{"IMG_1.jpg", "._IMG_1.jpg", "sub/._clip.MOV", "sub/clip.MOV"},
			want:    []string{"IMG_1.jpg", "clip.MOV"},
			summary: Summary{HiddenFiles: 2},
		},
		{
			name:    "hidden folders",
			files:   []string{"a.jpg", ".Trashes/501/deleted.jpg", "sub/.thumbnails/t.jpg"},
			want:    []string{"a.jpg"},
			summary: Summary{HiddenFolders: 2},
		},
		{
			name:  "hidden files that are not photos are not counted",
			files: []string{"a.jpg", ".DS_Store", "._notes.txt"},
			want:  []string{"a.jpg"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFiles(t, root, tt.files...)

			names, summary := scanNames(t, root)

			assert.ElementsMatch(t, tt.want, names)
			assert.Equal(t, tt.summary, summary)
		})
	}
}

func TestScanDirectoryOpensHiddenRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".private")
	writeFiles(t, root, "a.jpg")

	names, summary := scanNames(t, root)

	assert.Equal(t, []string{"a.jpg"}, names)
	assert.Equal(t, Summary{}, summary)
}

func TestScanDirectoryMissingRoot(t *testing.T) {
	var done bool
	summary, err := ScanDirectoryStreamSummary(context.Background(), filepath.Join(t.TempDir(), "gone"), 50,
		func(_ []model.Photo, d bool) { done = d })

	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.True(t, done, "the final callback must still run")
	assert.Equal(t, Summary{}, summary)
}

// Folder permissions cannot be taken away on Windows or from root, so the error
// handling is also tested by calling visit the way WalkDir does.
func TestWalkerVisitErrors(t *testing.T) {
	root := t.TempDir()
	entries, err := os.ReadDir(filepath.Dir(root))
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	denied := errors.New("permission denied")

	w := &walker{ctx: context.Background(), root: root}

	require.ErrorIs(t, w.visit(root, entries[0], denied), denied, "an unreadable root ends the scan")
	require.NoError(t, w.visit(filepath.Join(root, "locked"), entries[0], denied))
	assert.Equal(t, Summary{Unreadable: 1}, w.summary)
}

func TestScanDirectoryContinuesPastLockedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ignores Unix folder permissions")
	}
	root := t.TempDir()
	writeFiles(t, root, "a.jpg", "locked/hidden-away.jpg", "z/b.jpg")
	locked := filepath.Join(root, "locked")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(locked, 0o755)) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user can read the folder anyway")
	}

	names, summary := scanNames(t, root)

	assert.ElementsMatch(t, []string{"a.jpg", "b.jpg"}, names)
	assert.Equal(t, Summary{Unreadable: 1}, summary)
}

func TestScanDirectoryStopsWhenCancelled(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, "a.jpg", "b.jpg", "c.jpg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var found int
	_, err := ScanDirectoryStreamSummary(ctx, root, 1, func(batch []model.Photo, _ bool) {
		found += len(batch)
		cancel()
	})

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, found)
}
