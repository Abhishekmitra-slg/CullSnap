package app

import (
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEndPicksWith(t *testing.T) {
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.SetFlags([]string{"/p/1.cr3", "/p/2.cr3", "/p/3.cr3"}, "/p", storage.FlagPick))
	require.NoError(t, store.SetFlags([]string{"/p/4.cr3"}, "/p", storage.FlagReject))

	// 2.cr3 was asked for itself and did not arrive; 3.jpg did not arrive at all.
	endPicksWith(store, []model.Photo{{Path: "/p/1.jpg"}, {Path: "/p/2.jpg"}, {Path: "/p/2.cr3"}, {Path: "/p/3.jpg"}, {Path: "/p/4.jpg"}},
		[]string{"/p/1.jpg", "/p/2.jpg", "/p/4.jpg"},
		map[string]string{"/p/1.jpg": "/p/1.cr3", "/p/2.jpg": "/p/2.cr3", "/p/3.jpg": "/p/3.cr3", "/p/4.jpg": "/p/4.cr3"})

	picked, err := store.GetSelections("/p")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"/p/2.cr3": true, "/p/3.cr3": true}, picked)
	rejected, err := store.GetRejectedInDirectory("/p")
	require.NoError(t, err)
	assert.Equal(t, []string{"/p/4.cr3"}, rejected)
}
