package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhotoFlagsAndRatings(t *testing.T) {
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	a := NewApp(store)
	dir := t.TempDir()
	photos := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")}

	require.NoError(t, a.SetPhotoFlags(photos, dir, "reject"))
	rejected, err := a.GetRejected(dir)
	require.NoError(t, err)
	assert.Equal(t, photos, rejected)

	require.NoError(t, a.ToggleSelection(photos[0], dir, true))
	rejected, err = a.GetRejected(dir)
	require.NoError(t, err)
	assert.Equal(t, photos[1:], rejected)

	require.Error(t, a.SetPhotoFlags(photos, dir, "delete"))

	require.NoError(t, a.SetPhotoRatings(photos, 5))
	require.Error(t, a.SetPhotoRatings(photos, 6))
	require.Error(t, a.SetPhotoRatings(photos, -1))
	ratings, err := a.GetRatingsForDirectory(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{photos[0]: 5, photos[1]: 5}, ratings)
}
