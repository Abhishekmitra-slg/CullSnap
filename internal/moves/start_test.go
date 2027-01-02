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
