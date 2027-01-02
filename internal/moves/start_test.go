package moves

import (
	"context"
	"cullsnap/internal/photofiles"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrepareSearch(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	ctx := context.Background()

	run, _, err := a.PrepareSearch(ctx, dir, 8)
	require.NoError(t, err)
	_, _, err = a.PrepareSearch(ctx, dir, 8)
	require.ErrorIs(t, err, photofiles.ErrRunning, "the turn is taken before the search runs")
	require.NoError(t, run())

	chosen, err := a.KeepChosen(ctx, dir)
	require.NoError(t, err)
	assert.False(t, chosen)

	run, stop, err := a.PrepareSearch(ctx, dir, 8)
	require.NoError(t, err)
	stop()
	require.ErrorIs(t, run(), context.Canceled)
}

func TestAPreparedSearchKeepsWhatThePersonDid(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2", "IMG_3")
	ctx := context.Background()
	res := searched(t, a, dir)
	recent, err := store.GetRecents()
	require.NoError(t, err)

	run, _, err := a.PrepareSearch(ctx, dir, 8)
	require.NoError(t, err)
	// While it runs, the person chooses another photo to stay as well.
	require.NoError(t, a.SetSimilarKeep(dir, res.DuplicateGroups[0].Duplicates[0].Files[0].Path, true))
	before, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	require.ErrorIs(t, run(), ErrChosen)

	chosen, err := a.KeepChosen(ctx, dir)
	require.NoError(t, err)
	assert.True(t, chosen)
	after, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	now, err := store.GetRecents()
	require.NoError(t, err)
	assert.Equal(t, recent, now, "only the person's own search notes the folder")
}

func TestAPreparedSearchDoesNotNoteTheFolder(t *testing.T) {
	a, store := newDuplicatesApp(t)
	run, _, err := a.PrepareSearch(context.Background(), newDuplicatesFolder(t), 8)
	require.NoError(t, err)
	require.NoError(t, run())

	recent, err := store.GetRecents()
	require.NoError(t, err)
	assert.Empty(t, recent)
}
