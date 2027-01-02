package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/exporting"
	"cullsnap/internal/moves"
	"cullsnap/internal/ratings"
	"cullsnap/internal/xmp"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ratingApp returns an app that saves ratings to files, and a folder with photos.
// The worker waits so long that a test does its work itself.
func ratingApp(t *testing.T, names ...string) (app *App, dir string, photos []string) {
	t.Helper()
	app, _ = newDuplicatesApp(t)
	cfg := *app.config()
	cfg.RatingsInXMP = true
	app.settings.current.Store(&cfg)
	deps := app.ratingsDeps()
	deps.Delay = time.Hour
	app.ratings = ratings.New(deps)
	app.moves = moves.New(app.movesDeps())
	app.exports = exporting.New(app.exportingDeps())
	app.analysis = analysis.New(app.analysisDeps())
	dir = t.TempDir()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o644))
		photos = append(photos, path)
	}
	return app, dir, photos
}

func writeSidecar(t *testing.T, path string, stars int) {
	t.Helper()
	data, err := xmp.New(stars)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

func sidecarStars(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	stars, _, err := xmp.Rating(data)
	require.NoError(t, err)
	return stars
}

func (a *App) syncForTest(photos []string) {
	a.locks.Files.Lock()
	defer a.locks.Files.Unlock()
	a.ratings.WriteWaiting(context.Background())
	a.ratings.CompareNow(context.Background(), photos)
}

func stateOf(t *testing.T, a *App, dir string) *ratings.RatingFiles {
	t.Helper()
	state, err := a.GetRatingFiles(dir)
	require.NoError(t, err)
	return state
}

// seeQuestion is the window reading the state and putting the question on screen.
func seeQuestion(t *testing.T, a *App, dir string) {
	t.Helper()
	stateOf(t, a, dir)
	require.NoError(t, a.ShownRatingQuestion(dir))
}

func starsOf(t *testing.T, a *App, photo string) int {
	t.Helper()
	stars, err := a.store.GetRating(photo)
	require.NoError(t, err)
	return stars
}

// Nothing of a folder moves while a call for its rating files has not returned.
func TestNothingMovesWhileARatingCallIsOut(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	release := make(chan struct{})
	deps := app.ratingsDeps()
	deps.Delay, deps.Timeout = time.Hour, 50*time.Millisecond
	deps.BeforeSync = func(string) { <-release }
	app.ratings = ratings.New(deps)
	app.moves = moves.New(app.movesDeps())
	app.exports = exporting.New(app.exportingDeps())

	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	app.syncForTest(nil)
	require.NoError(t, app.SetPhotoFlags(photos, dir, "reject"))
	plan, err := app.PlanRejects(dir, false, nil)
	require.NoError(t, err)
	_, err = app.MoveRejects(dir, plan.ID)
	require.ErrorIs(t, err, ratings.ErrDriveNotAnswering)
	assert.FileExists(t, photos[0])

	close(release)
	assert.Eventually(t, func() bool { return !app.ratings.DriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
}

// The step before the switch stored "false" for everyone, so that does not count.
func TestRatingFilesAreOnUnlessSwitchedOff(t *testing.T) {
	app, _ := newDuplicatesApp(t)
	require.NoError(t, app.store.SetConfig("ratingsInXMP", "false"))
	assert.True(t, app.loadOrInitConfig("").RatingsInXMP)

	cfg := *app.config()
	cfg.RatingsInXMP = false
	require.NoError(t, app.SaveAppConfig(cfg))
	assert.False(t, app.loadOrInitConfig("").RatingsInXMP)
}

func TestResetKeepsTheChoiceAboutRatingFiles(t *testing.T) {
	app, dir, _ := ratingApp(t, "a.CR3")
	assert.True(t, stateOf(t, app, dir).Announce)
	require.NoError(t, app.AnnouncedRatingFiles())
	cfg := *app.config()
	cfg.RatingsInXMP = false
	require.NoError(t, app.SaveAppConfig(cfg))

	reset, err := app.ResetAppConfig()
	require.NoError(t, err)
	assert.False(t, reset.RatingsInXMP)
	cfg = *reset
	cfg.RatingsInXMP = true
	require.NoError(t, app.SaveAppConfig(cfg))
	assert.False(t, stateOf(t, app, dir).Announce)
}

// What the card of an assistant's request says about this setting, against the
// setting itself: no file is made for stars given before.
func TestSwitchingStarsInFilesOnMakesNoFileForEarlierStars(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3", "b.CR3")
	cfg := *app.config()
	cfg.RatingsInXMP = false
	app.settings.current.Store(&cfg)
	require.NoError(t, app.store.SaveRating(actor(app.store), photos[0], 4))
	writeSidecar(t, filepath.Join(dir, "b.xmp"), 3)
	app.ratings.Check(dir)

	require.NoError(t, app.SetSetting("ratingsInXMP", "true"))
	app.syncForTest(photos)
	assert.NoFileExists(t, filepath.Join(dir, "a.xmp"))
	assert.Equal(t, 3, starsOf(t, app, photos[1]), "stars of a file that is there are taken over")
}
