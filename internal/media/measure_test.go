package media

import (
	"context"
	"image"
	"image/jpeg"
	"io"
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

	width := func(path string) int {
		picture, err := server.LargePicture(context.Background(), path)
		require.NoError(t, err)
		defer func() { require.NoError(t, picture.Close()) }()
		config, err := jpeg.DecodeConfig(picture)
		require.NoError(t, err)
		return config.Width
	}
	assert.Equal(t, 640, width(big))
	assert.Equal(t, 100, width(small))
}

func TestFullPicture(t *testing.T) {
	dir := t.TempDir()
	server := NewServer(context.Background(), t.TempDir(), 0, false)
	path := filepath.Join(dir, "a.jpg")
	require.NoError(t, os.WriteFile(path, []byte("the file itself"), 0o600))

	_, err := server.FullPicture(path)
	require.Error(t, err, "the folder is not open")
	server.AllowDirectory(dir)

	picture, err := server.FullPicture(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, picture.Close()) }()
	data, err := io.ReadAll(picture)
	require.NoError(t, err)
	assert.Equal(t, "the file itself", string(data))
}
