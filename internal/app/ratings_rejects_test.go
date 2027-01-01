package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func moveRejected(t *testing.T, a *App, dir string, photos ...string) {
	t.Helper()
	require.NoError(t, a.SetPhotoFlags(photos, dir, "reject"))
	plan, err := a.PlanRejects(dir, false, nil)
	require.NoError(t, err)
	res, err := a.MoveRejects(dir, plan.ID)
	require.NoError(t, err)
	require.Empty(t, res.Errors)
	require.Len(t, res.Skipped, 0)
	time.Sleep(20 * time.Millisecond) // marks made from here on are later than the move
}

func undoRejected(t *testing.T, a *App, dir string) {
	t.Helper()
	res, err := a.UndoRejectMove(dir)
	require.NoError(t, err)
	require.Empty(t, res.Errors)
}

// Stars that are still waiting go into the file before it moves, and back.
func TestRejectMovesWriteWaitingRatingsFirst(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.jpg")
	moved := filepath.Join(dir, "CullSnap Rejects", "a.jpg")
	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	moveRejected(t, app, dir, photos[0])
	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "CullSnap Rejects", "a.jpg.xmp")))

	app.syncForTest([]string{moved}) // as opening the folder of rejects does
	require.NoError(t, app.SetPhotoRating(moved, 2))
	undoRejected(t, app, dir)
	assert.Equal(t, 2, starsOf(t, app, photos[0]))
}

// What was agreed about a path must not pass for a change made in CullSnap once
// the stars have left it: the file that has the name then keeps its own.
func TestUndoNeverTakesStarsFromAnotherPhotosFile(t *testing.T) {
	t.Run("restored under another name", func(t *testing.T) {
		app, dir, photos := ratingApp(t, "a.jpg")
		side := filepath.Join(dir, "a.jpg.xmp")
		require.NoError(t, app.SetPhotoRating(photos[0], 4))
		moveRejected(t, app, dir, photos[0])
		require.NoError(t, os.WriteFile(photos[0], []byte("a newcomer"), 0o644))
		writeSidecar(t, side, 4)
		undoRejected(t, app, dir)

		restored := filepath.Join(dir, "a_1.jpg")
		app.syncForTest([]string{photos[0], restored})
		assert.Equal(t, 4, sidecarStars(t, side))
		assert.Equal(t, 4, starsOf(t, app, restored))
	})
	t.Run("stars carried back", func(t *testing.T) {
		app, dir, photos := ratingApp(t, "a.jpg")
		rejects := filepath.Join(dir, "CullSnap Rejects")
		moved := filepath.Join(rejects, "a.jpg")
		moveRejected(t, app, dir, photos[0])
		require.NoError(t, app.SetPhotoRating(moved, 2))
		app.syncForTest([]string{moved})
		undoRejected(t, app, dir)

		require.NoError(t, os.WriteFile(moved, []byte("a newcomer"), 0o644))
		writeSidecar(t, filepath.Join(rejects, "a.jpg.xmp"), 2)
		app.syncForTest([]string{moved})
		assert.Equal(t, 2, sidecarStars(t, filepath.Join(rejects, "a.jpg.xmp")))
	})
	t.Run("stars cleared while moved", func(t *testing.T) {
		app, dir, photos := ratingApp(t, "a.jpg")
		rejects := filepath.Join(dir, "CullSnap Rejects")
		moved := filepath.Join(rejects, "a.jpg")
		side := filepath.Join(rejects, "a.jpg.xmp")
		require.NoError(t, app.SetPhotoRating(photos[0], 4))
		moveRejected(t, app, dir, photos[0])
		app.syncForTest([]string{moved}) // as opening the folder of rejects does
		// A clear that has not reached the file, as when the app quits at once or
		// the file could not be written.
		require.NoError(t, app.store.SaveRating(actor(app.store), moved, 0))
		undoRejected(t, app, dir)
		require.NoError(t, os.MkdirAll(rejects, 0o755))

		require.NoError(t, os.WriteFile(moved, []byte("a newcomer"), 0o644))
		writeSidecar(t, side, 4)
		app.syncForTest([]string{moved})
		assert.Equal(t, 4, sidecarStars(t, side))
		assert.Equal(t, 4, starsOf(t, app, moved))
	})
	t.Run("moved photo deleted", func(t *testing.T) {
		app, dir, photos := ratingApp(t, "a.jpg")
		side := filepath.Join(dir, "a.jpg.xmp")
		require.NoError(t, app.SetPhotoRating(photos[0], 4))
		moveRejected(t, app, dir, photos[0])
		require.NoError(t, os.Remove(filepath.Join(dir, "CullSnap Rejects", "a.jpg")))
		require.NoError(t, os.Remove(filepath.Join(dir, "CullSnap Rejects", "a.jpg.xmp")))
		undoRejected(t, app, dir)

		require.NoError(t, os.WriteFile(photos[0], []byte("a newcomer"), 0o644))
		writeSidecar(t, side, 4)
		app.syncForTest([]string{photos[0]})
		assert.Equal(t, 4, sidecarStars(t, side))
	})
}
