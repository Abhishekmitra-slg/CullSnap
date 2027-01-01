package ratings

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/storage"
	"cullsnap/internal/work"
	"cullsnap/internal/xmp"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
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

// fixture is a service with its database, and what App does around a mark.
type fixture struct {
	*Service
	store  *storage.SQLiteStore
	chosen atomic.Pointer[Settings]
}

// change changes what the person has chosen.
func (f *fixture) change(edit func(*Settings)) {
	set := *f.chosen.Load()
	edit(&set)
	f.chosen.Store(&set)
}

func (f *fixture) SetPhotoRating(path string, stars int) error {
	return f.SetPhotoRatings([]string{path}, stars)
}

func (f *fixture) SetPhotoRatings(paths []string, stars int) error {
	asked := f.AskedAbout(paths)
	if err := f.store.SaveRatings(actor(f.store), paths, stars); err != nil {
		return err
	}
	f.RatedByHand(paths, asked)
	return nil
}

func (f *fixture) ResolveRatings(dir string, useFiles bool) error {
	return f.Resolve(context.Background(), dir, useFiles)
}

func (f *fixture) SaveOlderRatings(dir string) error {
	return f.SaveOlder(context.Background(), dir)
}

// ratingFixture returns a service that saves ratings to files, and a folder with
// photos. The worker waits so long that a test does its work itself.
func ratingFixture(t *testing.T, names ...string) (f *fixture, dir string, photos []string) {
	t.Helper()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "cullsnap.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	f = &fixture{store: store}
	f.chosen.Store(&Settings{Enabled: true})
	f.Service = New(Deps{
		Store: store, Locks: &photofiles.Locks{}, Host: &work.Host{},
		Settings: func() Settings { return *f.chosen.Load() },
		Delay:    time.Hour,
	})
	dir = t.TempDir()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o644))
		photos = append(photos, path)
	}
	return f, dir, photos
}

func TestMain(m *testing.M) {
	// The service logs what it does.
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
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

func (f *fixture) syncForTest(photos []string) {
	f.locks.Files.Lock()
	defer f.locks.Files.Unlock()
	f.WriteWaiting(context.Background())
	f.CompareNow(context.Background(), photos)
}

func stateOf(t *testing.T, a *fixture, dir string) *RatingFiles {
	t.Helper()
	state, err := a.State(dir)
	require.NoError(t, err)
	return state
}

// seeQuestion is the window reading the state and putting the question on screen.
func seeQuestion(t *testing.T, a *fixture, dir string) {
	t.Helper()
	stateOf(t, a, dir)
	a.ShownQuestion(dir)
}

func starsOf(t *testing.T, a *fixture, photo string) int {
	t.Helper()
	stars, err := a.store.GetRating(photo)
	require.NoError(t, err)
	return stars
}

func TestRatingsFollowBothSides(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")

	require.NoError(t, s.SetPhotoRating(photos[0], 3))
	assert.Equal(t, 1, stateOf(t, s, dir).Waiting)
	s.syncForTest(photos)
	assert.Equal(t, 3, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, s, dir).Saved)

	writeSidecar(t, side, 5) // another program
	s.syncForTest(photos)
	assert.Equal(t, 5, starsOf(t, s, photos[0]))

	require.NoError(t, s.SetPhotoRatings(photos, 0))
	s.syncForTest(photos)
	assert.Equal(t, 0, sidecarStars(t, side))
}

func TestRatingsThatDifferAreAskedAbout(t *testing.T) {
	for name, useFiles := range map[string]bool{"the files": true, "CullSnap": false} {
		t.Run(name, func(t *testing.T) {
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
			writeSidecar(t, side, 4)

			s.syncForTest(photos)
			assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
			assert.Equal(t, 4, sidecarStars(t, side), "nothing is written")
			assert.Equal(t, 2, starsOf(t, s, photos[0]), "nothing is taken")
			seeQuestion(t, s, dir)

			require.NoError(t, s.ResolveRatings(dir, useFiles))
			want := 2
			if useFiles {
				want = 4
			}
			assert.Equal(t, want, sidecarStars(t, side))
			assert.Equal(t, want, starsOf(t, s, photos[0]))
			assert.Equal(t, 0, stateOf(t, s, dir).ToDecide)
		})
	}
}

func TestRatingAgainByHandDecides(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
	writeSidecar(t, side, 4)
	s.syncForTest(photos)
	seeQuestion(t, s, dir)

	require.NoError(t, s.SetPhotoRating(photos[0], 1))
	s.syncForTest(nil)

	assert.Equal(t, 1, sidecarStars(t, side))
	assert.Equal(t, 0, stateOf(t, s, dir).ToDecide)
}

func TestOlderRatingsAreOnlySavedOnAsking(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3", "b.JPG")
	for _, photo := range photos {
		require.NoError(t, s.store.SaveRating(actor(s.store), photo, 3))
	}

	s.syncForTest(photos)
	assert.Equal(t, 2, stateOf(t, s, dir).Unsaved)
	assert.NoFileExists(t, filepath.Join(dir, "a.xmp"))

	require.NoError(t, s.SaveOlderRatings(dir))
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(dir, "b.JPG.xmp")))
	assert.Equal(t, 2, stateOf(t, s, dir).Saved)
}

func TestRatingFilesOffTouchesNothing(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	writeSidecar(t, filepath.Join(dir, "a.xmp"), 4)
	s.change(func(set *Settings) { set.Enabled = false })

	require.NoError(t, s.SetPhotoRating(photos[0], 2))
	s.OpenedFolder(dir, photos)
	s.syncForTest(photos)

	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 2, starsOf(t, s, photos[0]))
	assert.Empty(t, stateOf(t, s, dir).Photos)
}

func TestNoRatingFilesBelowTheCache(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	s.change(func(set *Settings) { set.CacheDir = dir })

	require.NoError(t, s.SetPhotoRating(photos[0], 2))
	s.syncForTest(photos)

	assert.NoFileExists(t, filepath.Join(dir, "a.xmp"))
}

func TestRatingThatCannotBeSaved(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, os.WriteFile(side, []byte("not xml"), 0o644))

	require.NoError(t, s.SetPhotoRating(photos[0], 2))
	s.syncForTest(photos)

	assert.Equal(t, 1, stateOf(t, s, dir).Failed)
	data, err := os.ReadFile(side)
	require.NoError(t, err)
	assert.Equal(t, "not xml", string(data))
	assert.Equal(t, 2, starsOf(t, s, photos[0]))
}

func TestReadOnlyFolderKeepsTheStars(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions do not stop writing here")
	}
	s, dir, photos := ratingFixture(t, "a.CR3", "b.CR3")
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	require.NoError(t, s.SetPhotoRatings(photos, 2))
	s.syncForTest(nil)

	assert.Equal(t, 2, stateOf(t, s, dir).Failed)
	assert.True(t, s.folderBlocked(photos[0]))
}

func TestWorkerSavesAfterARating(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	s.delay = time.Millisecond

	require.NoError(t, s.SetPhotoRating(photos[0], 4))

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
	s, dir, photos := ratingFixture(t, "a.CR3")
	require.NoError(t, s.SetPhotoRating(photos[0], 4))

	s.writeBeforeQuit()

	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
}

func TestMovedPhotoKeepsWhatIsRemembered(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	require.NoError(t, s.SetPhotoRating(photos[0], 4))
	folders := &folderCache{}
	s.WriteWaiting(context.Background())
	s.compareSome(context.Background(), folders, photos)

	// Moved with its file, after the folder was listed.
	require.NoError(t, os.Remove(photos[0]))
	require.NoError(t, os.Remove(filepath.Join(dir, "a.xmp")))
	s.compareSome(context.Background(), folders, photos)

	row, known, err := s.store.GetRatingSidecar(photos[0])
	require.NoError(t, err)
	require.True(t, known)
	assert.Equal(t, 4, row.Rating)
}

func TestAnOfferNeverOverwritesStars(t *testing.T) {
	for name, settle := range map[string]func(t *testing.T, s *fixture, dir, photo string){
		"save older ratings": func(t *testing.T, s *fixture, dir, _ string) {
			t.Helper()
			require.NoError(t, s.SaveOlderRatings(dir))
		},
		"rated by hand": func(t *testing.T, s *fixture, _, photo string) {
			t.Helper()
			require.NoError(t, s.SetPhotoRating(photo, 3))
			s.syncForTest(nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 3))
			s.syncForTest(photos)
			require.Equal(t, 1, stateOf(t, s, dir).Unsaved)
			writeSidecar(t, side, 5) // another program, after the offer

			settle(t, s, dir, photos[0])

			assert.Equal(t, 5, sidecarStars(t, side))
			assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
		})
	}
}

func TestAKeyPressDoesNotAnswerALaterQuestion(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 5)
	require.NoError(t, s.SetPhotoRating(photos[0], 2))

	// The folder is compared before the rating is written.
	s.compareSome(context.Background(), &folderCache{}, photos)
	s.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
	assert.Equal(t, 2, starsOf(t, s, photos[0]))
	assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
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
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
			writeSidecar(t, side, 4)
			s.syncForTest(photos)
			require.Equal(t, 1, stateOf(t, s, dir).ToDecide)
			change(t, side)

			require.NoError(t, s.ResolveRatings(dir, true))

			assert.Equal(t, 2, starsOf(t, s, photos[0]))
			assert.Equal(t, 0, stateOf(t, s, dir).ToDecide)
		})
	}
}

func TestAnotherSidecarIsNotTakenForTheAgreedOne(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	full := filepath.Join(dir, "a.CR3.xmp")
	writeSidecar(t, full, 3)
	s.syncForTest(photos)
	require.Equal(t, 3, starsOf(t, s, photos[0]))

	short := filepath.Join(dir, "a.xmp") // preferred from now on
	writeSidecar(t, short, 0)
	s.syncForTest(photos)

	assert.Equal(t, 3, starsOf(t, s, photos[0]))
	assert.Equal(t, 0, sidecarStars(t, short))
	assert.Equal(t, 1, stateOf(t, s, dir).Unsaved)
}

func TestRatingsStayQueuedWhenCutOff(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3", "b.CR3")
	require.NoError(t, s.SetPhotoRatings(photos, 4))
	ended, cancel := context.WithCancel(context.Background())
	cancel()

	s.write(ended, s.takeWaiting(time.Now().Add(2*time.Hour)))
	assert.Equal(t, 2, stateOf(t, s, dir).Waiting)

	s.writeBeforeQuit()
	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "a.xmp")))
	assert.Equal(t, 4, sidecarStars(t, filepath.Join(dir, "b.xmp")))
}

func TestAnsweringAnOfferDoesNotAnswerAConflict(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 3))
	s.syncForTest(photos) // offered
	require.NoError(t, s.SetPhotoRating(photos[0], 2))
	writeSidecar(t, side, 5) // and compared before the rating is written
	s.compareSome(context.Background(), &folderCache{}, photos)

	s.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
}

func TestACorrectionDoesNotAnswerALaterQuestion(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 5)
	require.NoError(t, s.SetPhotoRating(photos[0], 2))
	s.compareSome(context.Background(), &folderCache{}, photos)

	require.NoError(t, s.SetPhotoRating(photos[0], 3))
	s.syncForTest(nil)

	assert.Equal(t, 5, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
}

// An answer covers what was asked about: stars another program has saved since
// are asked about again, not overwritten.
func TestAnswerDoesNotCoverLaterStarsOfTheFile(t *testing.T) {
	for name, useFiles := range map[string]bool{"the files": true, "CullSnap": false} {
		t.Run(name, func(t *testing.T) {
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
			writeSidecar(t, side, 4)
			s.syncForTest(photos)
			seeQuestion(t, s, dir)

			writeSidecar(t, side, 5)
			require.NoError(t, s.ResolveRatings(dir, useFiles))
			assert.Equal(t, 5, sidecarStars(t, side))
			assert.Equal(t, 2, starsOf(t, s, photos[0]))
			assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)

			seeQuestion(t, s, dir)
			require.NoError(t, s.ResolveRatings(dir, useFiles))
			want := 2
			if useFiles {
				want = 5
			}
			assert.Equal(t, want, sidecarStars(t, side))
			assert.Equal(t, want, starsOf(t, s, photos[0]))
		})
	}
}

// A star key decides a question only about what the window was asked: stars the
// file got since, also from another file or before a restart, are asked about.
func TestKeyPressDoesNotDecideWhatWasNotAsked(t *testing.T) {
	cases := map[string]func(t *testing.T, s *fixture, dir, side string) (file string, stars int){
		"the file changed": func(t *testing.T, s *fixture, dir, side string) (string, int) {
			seeQuestion(t, s, dir)
			writeSidecar(t, side, 5)
			return side, 5
		},
		"after a restart": func(t *testing.T, s *fixture, _, side string) (string, int) {
			s.seen = nil
			return side, 4
		},
		"another file now": func(t *testing.T, s *fixture, dir, side string) (string, int) {
			seeQuestion(t, s, dir)
			other := filepath.Join(dir, "a.CR3.xmp")
			writeSidecar(t, other, 4)
			require.NoError(t, os.Remove(side))
			return other, 4
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
			writeSidecar(t, side, 4)
			s.syncForTest(photos)
			file, stars := change(t, s, dir, side)

			require.NoError(t, s.SetPhotoRating(photos[0], 3))
			s.syncForTest(nil)

			assert.Equal(t, stars, sidecarStars(t, file))
			assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
		})
	}
}

// A file that changes during every try must not read as saved.
func TestFileThatKeepsChangingIsNotSaved(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	writeSidecar(t, side, 1)
	require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 1))
	s.syncForTest(photos)

	writes := 0
	// Another program saves between each read and write.
	s.beforeSync = func(string) { writeSidecar(t, side, 1) }
	s.beforeWrite = func() {
		writes++
		writeSidecar(t, side, 2)
	}
	require.NoError(t, s.SetPhotoRating(photos[0], 4))
	for range ratingTries {
		s.syncForTest(nil)
	}

	assert.Equal(t, ratingTries, writes)
	assert.Equal(t, 1, stateOf(t, s, dir).Failed)
	assert.Equal(t, 0, stateOf(t, s, dir).Saved)
}

// A drive that hangs holds up neither the other folders nor whoever waits for the
// files, and Stop ends a wait.
func TestHungDriveHoldsNothingUp(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	other := filepath.Join(t.TempDir(), "b.CR3")
	require.NoError(t, os.WriteFile(other, []byte("b"), 0o644))
	release := make(chan struct{})
	s.timeout = 2 * time.Second // ample for a healthy slow disk
	s.beforeSync = func(photo string) {
		if photo == photos[0] {
			<-release
		}
	}
	require.NoError(t, s.SetPhotoRating(photos[0], 4))
	require.NoError(t, s.SetPhotoRating(other, 3))

	s.syncForTest(nil)
	assert.Equal(t, 3, sidecarStars(t, filepath.Join(filepath.Dir(other), "b.xmp")))
	// Not saved, and still queued, also with stars given while it hangs.
	require.NoError(t, s.SetPhotoRating(photos[0], 5))
	s.syncForTest(nil)
	assert.Equal(t, 1, stateOf(t, s, dir).Waiting)
	assert.Equal(t, 0, stateOf(t, s, dir).Saved)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	s.locks.Files.Lock()
	require.ErrorIs(t, s.locks.Files.LockContext(ctx), context.DeadlineExceeded)
	s.locks.Files.Unlock()

	// Once the drive answers, the rating arrives.
	close(release)
	assert.Eventually(t, func() bool { return !s.DriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
	s.mu.Lock()
	s.timeout = 0 // the usual limit: this write must not be given up on
	s.mu.Unlock()
	s.syncForTest(nil)
	assert.Equal(t, 5, sidecarStars(t, filepath.Join(dir, "a.xmp")))
}

// Reading the state is not seeing the question, and a key press answers what was
// on screen when it was pressed, not what has been shown by the time of writing.
func TestOnlyTheQuestionOnScreenIsAnswered(t *testing.T) {
	for name, later := range map[string]bool{"never on screen": false, "shown after the press": true} {
		t.Run(name, func(t *testing.T) {
			s, dir, photos := ratingFixture(t, "a.CR3")
			side := filepath.Join(dir, "a.xmp")
			require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
			writeSidecar(t, side, 4)
			s.syncForTest(photos)
			stateOf(t, s, dir)

			require.NoError(t, s.SetPhotoRating(photos[0], 3))
			if later {
				s.ShownQuestion(dir)
			}
			s.syncForTest(nil)

			assert.Equal(t, 4, sidecarStars(t, side))
			assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
		})
	}
}

// A call that was given up on between reading and replacing leaves the file alone.
func TestAbandonedWriteDoesNotReplace(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	release := make(chan struct{})
	s.timeout = 50 * time.Millisecond
	s.beforeWrite = func() { <-release }
	require.NoError(t, s.SetPhotoRating(photos[0], 4))
	s.syncForTest(nil)

	close(release)
	assert.Eventually(t, func() bool { return !s.DriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
	assert.NoFileExists(t, side)
}

// An answer to one question does not cover a later one about the same stars.
func TestSettledQuestionIsNotAnsweredAgain(t *testing.T) {
	s, dir, photos := ratingFixture(t, "a.CR3")
	side := filepath.Join(dir, "a.xmp")
	require.NoError(t, s.store.SaveRating(actor(s.store), photos[0], 2))
	writeSidecar(t, side, 4)
	s.syncForTest(photos)
	seeQuestion(t, s, dir)
	require.NoError(t, s.ResolveRatings(dir, false))
	require.Equal(t, 2, sidecarStars(t, side))

	// Another program saves the same stars as before while the photo is rated.
	require.NoError(t, s.SetPhotoRating(photos[0], 3))
	writeSidecar(t, side, 4)
	s.syncForTest(nil)
	require.Equal(t, 1, stateOf(t, s, dir).ToDecide)

	require.NoError(t, s.SetPhotoRating(photos[0], 5))
	s.syncForTest(nil)

	assert.Equal(t, 4, sidecarStars(t, side))
	assert.Equal(t, 1, stateOf(t, s, dir).ToDecide)
}

func TestFileState(t *testing.T) {
	tests := []struct {
		name    string
		off     bool
		waiting bool
		row     *storage.RatingSidecar
		want    string
	}{
		{name: "nothing known"},
		{name: "saved", row: &storage.RatingSidecar{Rating: 3}, want: "saved"},
		{name: "conflict", row: &storage.RatingSidecar{Problem: storage.SidecarConflict}, want: "conflict"},
		{name: "waiting wins", waiting: true, row: &storage.RatingSidecar{Problem: storage.SidecarFailed}, want: "waiting"},
		{name: "files are not written", off: true, row: &storage.RatingSidecar{Rating: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, _, _ := ratingFixture(t)
			f.change(func(set *Settings) { set.Enabled = !tt.off })
			if tt.row != nil {
				tt.row.PhotoPath, tt.row.SidecarPath = "/p/a.cr3", "/p/a.xmp"
				require.NoError(t, f.store.SaveRatingSidecar(*tt.row))
			}
			if tt.waiting {
				f.waiting = map[string]waitingRating{"/p/a.cr3": {}}
			}
			assert.Equal(t, tt.want, f.FileState("/p/a.cr3"))
		})
	}
}
