package media

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLargePicture(t *testing.T) {
	server := NewServer(context.Background(), t.TempDir(), 2, false)
	dir := t.TempDir()
	write := func(name string, width int) string {
		path := filepath.Join(dir, name)
		f, err := os.Create(path)
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, width, width)), nil))
		require.NoError(t, f.Close())
		return path
	}
	big, small := write("big.jpg", 1200), write("small.jpg", 100)

	_, err := server.LargePicture(context.Background(), big)
	require.Error(t, err, "the folder is not open")
	server.AllowDirectory(dir)

	got, err := server.LargePicture(context.Background(), big)
	require.NoError(t, err)
	assert.NotEqual(t, big, got)
	assert.FileExists(t, got)

	got, err = server.LargePicture(context.Background(), small)
	require.NoError(t, err)
	assert.Equal(t, small, got)
}
