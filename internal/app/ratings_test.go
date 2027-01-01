package app

import (
	"context"
	"cullsnap/internal/storage"
	"cullsnap/internal/xmp"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecideRating(t *testing.T) {
	const unknown = storage.UnknownRating
	none := fileRating{}
	noField := fileRating{exists: true}
	says := func(n int) fileRating { return fileRating{exists: true, rated: true, stars: n} }
	for name, c := range map[string]struct {
		d, b   int
		file   fileRating
		byHand bool
		want   ratingAction
	}{
		"the same":                        {3, 1, says(3), false, ratingAgrees},
		"no file and no stars":            {0, unknown, none, false, ratingAgrees},
		"changed in CullSnap":             {4, 2, says(2), false, ratingWrite},
		"changed elsewhere":               {2, 2, says(4), false, ratingTake},
		"cleared elsewhere":               {2, 2, says(0), false, ratingTake},
		"field lost":                      {2, 2, noField, false, ratingAsk},
		"file gone":                       {2, 2, none, false, ratingForget},
		"file gone, then rated":           {4, 2, none, true, ratingWrite},
		"never compared, no stars":        {0, unknown, says(4), false, ratingTake},
		"older rating, no file":           {3, unknown, none, false, ratingOffer},
		"older rating, file without":      {3, unknown, noField, false, ratingOffer},
		"older rating, file differs":      {3, unknown, says(4), false, ratingAsk},
		"rated now, no file":              {3, unknown, none, true, ratingWrite},
		"rated now, file deleted":         {2, 2, none, true, ratingWrite},
		"rated as before, file changed":   {2, 2, says(4), true, ratingAsk},
		"rated now, file differs":         {3, unknown, says(4), true, ratingAsk},
		"cleared now, file never seen":    {0, unknown, says(4), true, ratingAsk},
		"all three differ":                {1, 2, says(3), false, ratingAsk},
		"all three differ after a rating": {1, 2, says(3), true, ratingAsk},
	} {
		assert.Equal(t, c.want, decideRating(c.d, c.b, c.file, c.byHand), name)
	}
}

// ratingApp returns an app that saves ratings to files, and a folder with photos.
// The worker waits so long that a test does its work itself.
func ratingApp(t *testing.T, names ...string) (app *App, dir string, photos []string) {
	t.Helper()
	app, _ = newDuplicatesApp(t)
	cfg := *app.config()
	cfg.RatingsInXMP = true
	app.settings.current.Store(&cfg)
	app.ratingFiles.delay = time.Hour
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
	a.writeWaitingRatings(context.Background())
	a.compareRatings(context.Background(), &ratingFolders{}, photos)
}

func stateOf(t *testing.T, a *App, dir string) *RatingFiles {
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

func TestRatingsFollowBothSides(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")

	require.NoError(t, app.SetPhotoRating(photos[0], 3))
	assert.Equal(t, 1, stateOf(t, app, dir).Waiting)
	app.syncForTest(photos)
	assert.Equal(t, 3, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, app, dir).Saved)

	writeSidecar(t, side, 5) // another program
	app.syncForTest(photos)
	assert.Equal(t, 5, starsOf(t, app, photos[0]))

	require.NoError(t, app.SetPhotoRatings(photos, 0))
	app.syncForTest(photos)
	assert.Equal(t, 0, sidecarStars(t, side))
}

func TestRatingsThatDifferAreAskedAbout(t *testing.T) {
	for name, useFiles := range map[string]bool{"the files": true, "CullSnap": false} {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 2))
			writeSidecar(t, side, 4)

			app.syncForTest(photos)
			assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
			assert.Equal(t, 4, sidecarStars(t, side), "nothing is written")
			assert.Equal(t, 2, starsOf(t, app, photos[0]), "nothing is taken")
			seeQuestion(t, app, dir)

			require.NoError(t, app.ResolveRatings(dir, useFiles))
			want := 2
			if useFiles {
				want = 4
			}
			assert.Equal(t, want, sidecarStars(t, side))
			assert.Equal(t, want, starsOf(t, app, photos[0]))
			assert.Equal(t, 0, stateOf(t, app, dir).ToDecide)
		})
	}
}

func TestRatingAgainByHandDecides(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, app.store.SaveRating(photos[0], 2))
	writeSidecar(t, side, 4)
	app.syncForTest(photos)
	seeQuestion(t, app, dir)

	require.NoError(t, app.SetPhotoRating(photos[0], 1))
	app.syncForTest(nil)

	assert.Equal(t, 1, sidecarStars(t, side))
	assert.Equal(t, 0, stateOf(t, app, dir).ToDecide)
}

func TestOlderRatingsAreOnlySavedOnAsking(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3", "b.JPG")
	for _, photo := range photos {
		require.NoError(t, app.store.SaveRating(photo, 3))
	}

	app.syncForTest(photos)
	assert.Equal(t, 2, stateOf(t, app, dir).Unsaved)
	assert.NoFileExists(t, filepath.Join(dir, "a.xmp"))

	require.NoError(t, app.SaveOlderRatings(dir))
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(dir, "b.JPG.xmp")))
	assert.Equal(t, 2, stateOf(t, app, dir).Saved)
}

func TestRatingFilesOffTouchesNothing(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	writeSidecar(t, filepath.Join(dir, "a.xmp"), 4)
	cfg := *app.config()
	cfg.RatingsInXMP = false
	app.settings.current.Store(&cfg)

	require.NoError(t, app.SetPhotoRating(photos[0], 2))
	app.openedRatingFolder(dir, photos)
	app.syncForTest(photos)

	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 2, starsOf(t, app, photos[0]))
	assert.Empty(t, stateOf(t, app, dir).Photos)
}

func TestNoRatingFilesBelowTheCache(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	cfg := *app.config()
	cfg.CacheDir = dir
	app.settings.current.Store(&cfg)

	require.NoError(t, app.SetPhotoRating(photos[0], 2))
	app.syncForTest(photos)

	assert.NoFileExists(t, filepath.Join(dir, "a.xmp"))
}

func TestRatingThatCannotBeSaved(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, os.WriteFile(side, []byte("not xml"), 0o644))

	require.NoError(t, app.SetPhotoRating(photos[0], 2))
	app.syncForTest(photos)

	assert.Equal(t, 1, stateOf(t, app, dir).Failed)
	data, err := os.ReadFile(side)
	require.NoError(t, err)
	assert.Equal(t, "not xml", string(data))
	assert.Equal(t, 2, starsOf(t, app, photos[0]))
}

func TestReadOnlyFolderKeepsTheStars(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions do not stop writing here")
	}
	app, dir, photos := ratingApp(t, "a.CR3", "b.CR3")
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	require.NoError(t, app.SetPhotoRatings(photos, 2))
	app.syncForTest(nil)

	assert.Equal(t, 2, stateOf(t, app, dir).Failed)
	assert.True(t, app.ratingFolderBlocked(photos[0]))
}

func TestWorkerSavesAfterARating(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	app.ratingFiles.delay = time.Millisecond

	require.NoError(t, app.SetPhotoRating(photos[0], 4))

	require.Eventually(t, func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "a.xmp"))
		if err != nil {
			return false
		}
		stars, found, err := xmp.Rating(data)
		return err == nil && found && stars == 4
	}, 5*time.Second, 10*time.Millisecond)
}

func TestWaitingRatingsAreSavedOnQuit(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	require.NoError(t, app.SetPhotoRating(photos[0], 4))

	app.writeRatingsBeforeQuit()

	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
}

func TestMovedPhotoKeepsWhatIsRemembered(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	listings := &ratingFolders{}
	app.writeWaitingRatings(context.Background())
	app.compareRatings(context.Background(), listings, photos)

	// Moved with its file, after the folder was listed.
	require.NoError(t, os.Remove(photos[0]))
	require.NoError(t, os.Remove(filepath.Join(dir, "a.xmp")))
	app.compareRatings(context.Background(), listings, photos)

	row, known, err := app.store.GetRatingSidecar(photos[0])
	require.NoError(t, err)
	require.True(t, known)
	assert.Equal(t, 4, row.Rating)
}

func TestAnOfferNeverOverwritesStars(t *testing.T) {
	for name, settle := range map[string]func(t *testing.T, app *App, dir, photo string){
		"save older ratings": func(t *testing.T, app *App, dir, _ string) {
			t.Helper()
			require.NoError(t, app.SaveOlderRatings(dir))
		},
		"rated by hand": func(t *testing.T, app *App, _, photo string) {
			t.Helper()
			require.NoError(t, app.SetPhotoRating(photo, 3))
			app.syncForTest(nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 3))
			app.syncForTest(photos)
			require.Equal(t, 1, stateOf(t, app, dir).Unsaved)
			writeSidecar(t, side, 5) // another program, after the offer

			settle(t, app, dir, photos[0])

			assert.Equal(t, 5, sidecarStars(t, side))
			assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
		})
	}
}

func TestAKeyPressDoesNotAnswerALaterQuestion(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 5)
	require.NoError(t, app.SetPhotoRating(photos[0], 2))

	// The folder is compared before the rating is written.
	app.compareRatings(context.Background(), &ratingFolders{}, photos)
	app.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
	assert.Equal(t, 2, starsOf(t, app, photos[0]))
	assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
}

func TestUsingFilesThatSayNothingKeepsTheStars(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, side string){
		"file gone": func(t *testing.T, side string) {
			t.Helper()
			require.NoError(t, os.Remove(side))
		},
		"field gone": func(t *testing.T, side string) {
			t.Helper()
			require.NoError(t, os.WriteFile(side, []byte(`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description/></rdf:RDF>`), 0o644))
		},
	} {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 2))
			writeSidecar(t, side, 4)
			app.syncForTest(photos)
			require.Equal(t, 1, stateOf(t, app, dir).ToDecide)
			change(t, side)

			require.NoError(t, app.ResolveRatings(dir, true))

			assert.Equal(t, 2, starsOf(t, app, photos[0]))
			assert.Equal(t, 0, stateOf(t, app, dir).ToDecide)
		})
	}
}

func TestAnotherSidecarIsNotTakenForTheAgreedOne(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	full := filepath.Join(dir, "a.CR3.xmp")
	writeSidecar(t, full, 3)
	app.syncForTest(photos)
	require.Equal(t, 3, starsOf(t, app, photos[0]))

	short := filepath.Join(dir, "a.xmp") // preferred from now on
	writeSidecar(t, short, 0)
	app.syncForTest(photos)

	assert.Equal(t, 3, starsOf(t, app, photos[0]))
	assert.Equal(t, 0, sidecarStars(t, short))
	assert.Equal(t, 1, stateOf(t, app, dir).Unsaved)
}

func TestRatingsStayQueuedWhenCutOff(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3", "b.CR3")
	require.NoError(t, app.SetPhotoRatings(photos, 4))
	ended, cancel := context.WithCancel(context.Background())
	cancel()

	app.writeRatings(ended, app.takeWaiting(time.Now().Add(2*time.Hour)))
	assert.Equal(t, 2, stateOf(t, app, dir).Waiting)

	app.writeRatingsBeforeQuit()
	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "b.xmp")))
}

func TestAnsweringAnOfferDoesNotAnswerAConflict(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, app.store.SaveRating(photos[0], 3))
	app.syncForTest(photos) // offered
	require.NoError(t, app.SetPhotoRating(photos[0], 2))
	writeSidecar(t, side, 5) // and compared before the rating is written
	app.compareRatings(context.Background(), &ratingFolders{}, photos)

	app.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
}

func TestACorrectionDoesNotAnswerALaterQuestion(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 5)
	require.NoError(t, app.SetPhotoRating(photos[0], 2))
	app.compareRatings(context.Background(), &ratingFolders{}, photos)

	require.NoError(t, app.SetPhotoRating(photos[0], 3))
	app.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
}

// An answer covers what was asked about: stars another program has saved since
// are asked about again, not overwritten.
func TestAnswerDoesNotCoverLaterStarsOfTheFile(t *testing.T) {
	for name, useFiles := range map[string]bool{"the files": true, "CullSnap": false} {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 2))
			writeSidecar(t, side, 4)
			app.syncForTest(photos)
			seeQuestion(t, app, dir)

			writeSidecar(t, side, 5)
			require.NoError(t, app.ResolveRatings(dir, useFiles))
			assert.Equal(t, 5, sidecarStars(t, side))
			assert.Equal(t, 2, starsOf(t, app, photos[0]))
			assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)

			seeQuestion(t, app, dir)
			require.NoError(t, app.ResolveRatings(dir, useFiles))
			want := 2
			if useFiles {
				want = 5
			}
			assert.Equal(t, want, sidecarStars(t, side))
			assert.Equal(t, want, starsOf(t, app, photos[0]))
		})
	}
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

// A star key decides a question only about what the window was asked: stars the
// file got since, also from another file or before a restart, are asked about.
func TestKeyPressDoesNotDecideWhatWasNotAsked(t *testing.T) {
	cases := map[string]func(t *testing.T, app *App, dir, side string) (file string, stars int){
		"the file changed": func(t *testing.T, app *App, dir, side string) (string, int) {
			seeQuestion(t, app, dir)
			writeSidecar(t, side, 5)
			return side, 5
		},
		"after a restart": func(t *testing.T, app *App, _, side string) (string, int) {
			app.ratingFiles.seen = nil
			return side, 4
		},
		"another file now": func(t *testing.T, app *App, dir, side string) (string, int) {
			seeQuestion(t, app, dir)
			other := filepath.Join(dir, "a.CR3.xmp")
			writeSidecar(t, other, 4)
			require.NoError(t, os.Remove(side))
			return other, 4
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 2))
			writeSidecar(t, side, 4)
			app.syncForTest(photos)
			file, stars := change(t, app, dir, side)

			require.NoError(t, app.SetPhotoRating(photos[0], 3))
			app.syncForTest(nil)

			assert.Equal(t, stars, sidecarStars(t, file))
			assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
		})
	}
}

// A file that changes during every try must not read as saved.
func TestFileThatKeepsChangingIsNotSaved(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 1)
	require.NoError(t, app.store.SaveRating(photos[0], 1))
	app.syncForTest(photos)

	writes := 0
	// Another program saves between each read and write.
	app.ratingFiles.beforeSync = func(string) { writeSidecar(t, side, 1) }
	app.ratingFiles.beforeWrite = func() {
		writes++
		writeSidecar(t, side, 2)
	}
	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	for range ratingTries {
		app.syncForTest(nil)
	}

	assert.Equal(t, ratingTries, writes)
	assert.Equal(t, 1, stateOf(t, app, dir).Failed)
	assert.Equal(t, 0, stateOf(t, app, dir).Saved)
}

// A drive that hangs holds up neither the other folders nor whoever waits for the
// files, and Stop ends a wait.
func TestHungDriveHoldsNothingUp(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	other := filepath.Join(t.TempDir(), "b.CR3")
	require.NoError(t, os.WriteFile(other, []byte("b"), 0o644))
	release := make(chan struct{})
	app.ratingFiles.timeout = 2 * time.Second // ample for a healthy slow disk
	app.ratingFiles.beforeSync = func(photo string) {
		if photo == photos[0] {
			<-release
		}
	}
	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	require.NoError(t, app.SetPhotoRating(other, 3))

	app.syncForTest(nil)
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(filepath.Dir(other), "b.xmp")))
	// Not saved, and still queued, also with stars given while it hangs.
	require.NoError(t, app.SetPhotoRating(photos[0], 5))
	app.syncForTest(nil)
	assert.Equal(t, 1, stateOf(t, app, dir).Waiting)
	assert.Equal(t, 0, stateOf(t, app, dir).Saved)
	// Nothing of that folder moves while a call for it is out.
	require.NoError(t, app.SetPhotoFlags(photos[:1], dir, "reject"))
	plan, err := app.PlanRejects(dir, false, nil)
	require.NoError(t, err)
	_, err = app.MoveRejects(dir, plan.ID)
	require.ErrorIs(t, err, errDriveNotAnswering)
	assert.FileExists(t, photos[0])

	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	app.locks.Files.Lock()
	require.ErrorIs(t, app.locks.Files.LockContext(ctx), context.DeadlineExceeded)
	app.locks.Files.Unlock()

	// Once the drive answers, the rating arrives.
	close(release)
	assert.Eventually(t, func() bool { return !app.ratingDriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
	app.ratingFiles.mu.Lock()
	app.ratingFiles.timeout = 0 // the usual limit: this write must not be given up on
	app.ratingFiles.mu.Unlock()
	app.syncForTest(nil)
	assert.Equal(t, 5, sidecarStars(t, filepath.Join(dir, "a.xmp")))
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

// Reading the state is not seeing the question, and a key press answers what was
// on screen when it was pressed, not what has been shown by the time of writing.
func TestOnlyTheQuestionOnScreenIsAnswered(t *testing.T) {
	for name, later := range map[string]bool{"never on screen": false, "shown after the press": true} {
		t.Run(name, func(t *testing.T) {
			app, dir, photos := ratingApp(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, app.store.SaveRating(photos[0], 2))
			writeSidecar(t, side, 4)
			app.syncForTest(photos)
			stateOf(t, app, dir)

			require.NoError(t, app.SetPhotoRating(photos[0], 3))
			if later {
				require.NoError(t, app.ShownRatingQuestion(dir))
			}
			app.syncForTest(nil)

			assert.Equal(t, 4, sidecarStars(t, side))
			assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
		})
	}
}

// A call that was given up on between reading and replacing leaves the file alone.
func TestAbandonedWriteDoesNotReplace(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	release := make(chan struct{})
	app.ratingFiles.timeout = 50 * time.Millisecond
	app.ratingFiles.beforeWrite = func() { <-release }
	require.NoError(t, app.SetPhotoRating(photos[0], 4))
	app.syncForTest(nil)

	close(release)
	assert.Eventually(t, func() bool { return !app.ratingDriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
	assert.NoFileExists(t, side)
}

// An answer to one question does not cover a later one about the same stars.
func TestSettledQuestionIsNotAnsweredAgain(t *testing.T) {
	app, dir, photos := ratingApp(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, app.store.SaveRating(photos[0], 2))
	writeSidecar(t, side, 4)
	app.syncForTest(photos)
	seeQuestion(t, app, dir)
	require.NoError(t, app.ResolveRatings(dir, false))
	require.Equal(t, 2, sidecarStars(t, side))

	// Another program saves the same stars as before while the photo is rated.
	require.NoError(t, app.SetPhotoRating(photos[0], 3))
	writeSidecar(t, side, 4)
	app.syncForTest(nil)
	require.Equal(t, 1, stateOf(t, app, dir).ToDecide)

	require.NoError(t, app.SetPhotoRating(photos[0], 5))
	app.syncForTest(nil)

	assert.Equal(t, 4, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, app, dir).ToDecide)
}
