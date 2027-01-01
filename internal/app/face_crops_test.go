package app

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetFaceCrops(t *testing.T) {
	a := photoInfoApp(t)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = cache
	a.FullPicture = func(path string) (io.ReadSeekCloser, error) { return os.Open(path) }
	a.PathAllowed = func(string) bool { return true }
	path := detailsJPEG(t, "a.jpg")

	faces, err := a.GetFaceCrops(path)
	require.NoError(t, err)
	assert.Empty(t, faces, "not analyzed")

	info, err := os.Stat(path)
	require.NoError(t, err)
	score := storage.AIScore{PhotoPath: path, FaceCount: 2, FileSize: info.Size(), FileModified: info.ModTime().UnixNano()}
	require.NoError(t, a.store.SaveAIScore(actor(a.store), &score))
	require.NoError(t, a.store.ReplaceFaceDetections(actor(a.store), path, []storage.FaceDetection{
		{PhotoPath: path, BboxX: 0, BboxY: 0, BboxW: 30, BboxH: 30},
		{PhotoPath: path, BboxX: 120, BboxY: 90, BboxW: 60, BboxH: 60},
	}, 0))

	faces, err = a.GetFaceCrops(path)
	require.NoError(t, err)
	require.Len(t, faces, 2)
	assert.InDelta(t, 0.5, faces[0].X, 1e-9, "the larger face first")
	assert.InDelta(t, 0.4, faces[0].Y, 1e-9)
	assert.Zero(t, faces[0].ClusterID)
	assert.FileExists(t, faces[0].Picture)
	assert.Equal(t, "faces", filepath.Base(filepath.Dir(faces[0].Picture)))

	t.Run("a small face that may have closed eyes is there", func(t *testing.T) {
		var found []storage.FaceDetection
		for side := 20; side <= 80; side += 10 {
			found = append(found, storage.FaceDetection{PhotoPath: path, BboxW: side, BboxH: side, EyeBlink: 0.1})
		}
		found[0].EyeBlink = 0.9 // the smallest of seven
		require.NoError(t, a.store.ReplaceFaceDetections(actor(a.store), path, found, 0))

		faces, err := a.GetFaceCrops(path)
		require.NoError(t, err)
		require.Len(t, faces, cullImage.MaxFaceCrops+1)
		assert.Equal(t, eyesMayBeClosed, faces[cullImage.MaxFaceCrops].Eyes)
	})

	t.Run("none for a closed folder, also when they are cached", func(t *testing.T) {
		a.PathAllowed = func(string) bool { return false }
		defer func() { a.PathAllowed = func(string) bool { return true } }()
		_, err := a.GetFaceCrops(path)
		require.ErrorContains(t, err, "not in a folder that is open")
	})

	t.Run("clearing AI data removes the pictures of faces", func(t *testing.T) {
		person := filepath.Join(cache.CacheDir(), "face-ab.jpg")
		other := filepath.Join(cache.CacheDir(), "thumb.jpg")
		require.NoError(t, os.WriteFile(person, []byte("x"), 0o600))
		require.NoError(t, os.WriteFile(other, []byte("x"), 0o600))

		require.NoError(t, a.clearFacePictures())

		assert.NoFileExists(t, faces[0].Picture)
		assert.NoFileExists(t, person)
		assert.FileExists(t, other)
	})

	t.Run("a changed file has none", func(t *testing.T) {
		score.FileSize++
		require.NoError(t, a.store.SaveAIScore(actor(a.store), &score))
		faces, err := a.GetFaceCrops(path)
		require.NoError(t, err)
		assert.Empty(t, faces)
	})
}

func TestANewPhotoEndsTheFacesOfTheOneBefore(t *testing.T) {
	a := photoInfoApp(t)
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.replaceFaceRead(cancel)
	a.replaceFaceRead(func() {})
	require.ErrorIs(t, first.Err(), context.Canceled)
}
