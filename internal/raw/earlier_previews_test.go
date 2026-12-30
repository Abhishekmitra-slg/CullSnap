package raw

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRemoveEarlierPreviews(t *testing.T) {
	const name = "0123456789abcdef0123456789abcdef"
	tests := []struct {
		name      string
		files     []string
		remaining []string
		dirGone   bool
	}{
		{"only previews", []string{name + ".jpg", name + ".jpg.tmp"}, nil, true},
		{
			"other files stay",
			[]string{name + ".jpg", "holiday.jpg", name + ".png", "0123.jpg", name + ".jpg.bak"},
			[]string{"holiday.jpg", name + ".png", "0123.jpg", name + ".jpg.bak"},
			false,
		},
		{"empty", nil, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "previews")
			require.NoError(t, os.Mkdir(dir, 0o700))
			for _, f := range tt.files {
				require.NoError(t, os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600))
			}

			require.NoError(t, RemoveEarlierPreviews(context.Background(), dir, t.TempDir()))

			if tt.dirGone {
				assert.NoDirExists(t, dir)
				return
			}
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			var got []string
			for _, e := range entries {
				got = append(got, e.Name())
			}
			assert.ElementsMatch(t, tt.remaining, got)
		})
	}
}

func TestRemoveEarlierPreviewsLeavesTheCurrentCache(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "0123456789abcdef0123456789abcdef.jpg")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	require.NoError(t, RemoveEarlierPreviews(context.Background(), dir, dir))
	assert.FileExists(t, file)

	assert.NoError(t, RemoveEarlierPreviews(context.Background(), filepath.Join(dir, "missing"), dir))
}

func TestRemoveEarlierPreviewsStops(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "0123456789abcdef0123456789abcdef.jpg")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.ErrorIs(t, RemoveEarlierPreviews(ctx, dir, t.TempDir()), context.Canceled)
	assert.FileExists(t, file)
}
