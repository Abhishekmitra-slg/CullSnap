package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSimilarGroups(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	first := []SimilarFile{
		{Group: 0, Path: "/s/z.jpg", Keep: true, Size: 1, Modified: 2, Reason: "Sharpest"},
		{Group: 0, Path: "/s/a.jpg", Size: 3, Modified: 4},
		{Group: 1, Path: "/s/b.jpg", Keep: true},
	}
	require.NoError(t, store.ReplaceSimilarGroups("/s", first))
	require.NoError(t, store.ReplaceSimilarGroups("/other", []SimilarFile{{Path: "/other/a.jpg"}}))
	got, err := store.SimilarFiles("/s")
	require.NoError(t, err)
	assert.Equal(t, first, got, "the order within a group is kept")

	require.NoError(t, store.SetSimilarKeep(actor(store), "/s", map[string]bool{"/s/z.jpg": false, "/s/a.jpg": true}))
	got, err = store.SimilarFiles("/s")
	require.NoError(t, err)
	assert.False(t, got[0].Keep)
	assert.True(t, got[1].Keep)

	require.NoError(t, store.ReplaceSimilarGroups("/s", nil))
	got, err = store.SimilarFiles("/s")
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = store.SimilarFiles("/other")
	require.NoError(t, err)
	assert.Len(t, got, 1)
}

func TestReplaceFolderNeverJoinsGroups(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.ReplaceSimilarGroups("/old", []SimilarFile{{Path: "/old/a.jpg"}}))
	require.NoError(t, store.ReplaceSimilarGroups("/new", []SimilarFile{{Path: "/new/b.jpg"}}))

	require.NoError(t, store.ReplaceFolder("/old", "/new"))
	for _, dir := range []string{"/old", "/new"} {
		got, err := store.SimilarFiles(dir)
		require.NoError(t, err)
		assert.Empty(t, got, dir)
	}
}
