package app

import (
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetMarksWritesOnlyTheStarsItChanges(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3", "b.CR3")

	left, err := app.SetMarks(dir, []storage.MarkChange{
		{Path: photos[0], SetStars: true, StarsTo: 4},
		{Path: photos[1], SetFlag: true, FlagFrom: "none", FlagTo: "reject"},
	})
	require.NoError(t, err)
	assert.Empty(t, left)
	app.syncForTest(photos)

	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.NoFileExists(t, filepath.Join(dir, "b.xmp"))
	rejected, err := app.GetRejected(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{photos[1]}, rejected)
}

func TestSetMarksLeavesStarsRatedElsewhere(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, app.SetPhotoRatings(photos, 3))
	app.syncForTest(photos)
	writeSidecar(t, side, 5) // another program
	app.syncForTest(photos)
	before, err := os.ReadFile(side)
	require.NoError(t, err)

	left, err := app.SetMarks(dir, []storage.MarkChange{{Path: photos[0], SetStars: true, StarsFrom: 3}})
	require.NoError(t, err)
	assert.Equal(t, photos, left)
	assert.Zero(t, stateOf(t, app, dir).Waiting)
	app.syncForTest(photos)

	after, err := os.ReadFile(side)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, 5, starsOf(t, app, photos[0]))
}

// Lightroom changes the stars between a rating and its undo: the undo must not
// count as the answer to the question, or those stars would be overwritten.
func TestSetMarksAnswersNoQuestion(t *testing.T) {
	undo := func(t *testing.T, app *App, dir, photo string, from, to int) {
		t.Helper()
		left, err := app.SetMarks(dir, []storage.MarkChange{{Path: photo, SetStars: true, StarsFrom: from, StarsTo: to}})
		require.NoError(t, err)
		require.Empty(t, left)
	}
	agreeOn := func(t *testing.T, stars int) (app *App, dir string, photos []string, side string) {
		t.Helper()
		app, dir, photos = ratingApp(t, "a.CR3")
		require.NoError(t, app.SetPhotoRatings(photos, stars))
		app.syncForTest(photos)
		return app, dir, photos, filepath.Join(dir, "a.xmp")
	}

	t.Run("the question is on screen", func(t *testing.T) {
		app, dir, photos, side := agreeOn(t, 2)
		writeSidecar(t, side, 5) // another program
		require.NoError(t, app.SetPhotoRatings(photos, 3))
		app.syncForTest(photos)
		seeQuestion(t, app, dir)

		undo(t, app, dir, photos[0], 3, 2)
		app.syncForTest(photos)

		assert.Equal(t, 5, sidecarStars(t, side))
	})

	t.Run("an answer still waits", func(t *testing.T) {
		app, dir, photos, side := agreeOn(t, 2)
		writeSidecar(t, side, 5)
		require.NoError(t, app.SetPhotoRatings(photos, 3))
		app.syncForTest(photos)
		seeQuestion(t, app, dir)
		require.NoError(t, app.SetPhotoRatings(photos, 4)) // answers, and waits

		undo(t, app, dir, photos[0], 4, 3)
		app.syncForTest(photos)

		assert.Equal(t, 5, sidecarStars(t, side))
	})
}
