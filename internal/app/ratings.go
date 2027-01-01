package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"cullsnap/internal/sidecar"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

// Star ratings are also kept in .xmp files beside the photos, so that other
// programs see them. The database is written first and never waits for the disk
// of the photos. One background worker then makes the file and the database
// agree, going by what the file said when they last did. There is no list that
// could be lost: what a crash or an unplugged drive left unsaved is found by the
// same comparison when the folder is opened again.

const (
	// ratingsInXMPKey holds "false" once the person has switched the files off.
	// Not "ratingsInXMP": the step before the switch existed stored "false" under
	// that name for everyone.
	ratingsInXMPKey = "saveRatingsInXMP"

	ratingDelay      = 400 * time.Millisecond // after the last change of a photo
	ratingBusyWait   = time.Second            // while files are exported or moved
	ratingQuitLimit  = 2 * time.Second
	ratingFocusAfter = 30 * time.Second
	ratingBatch      = 50 // photos compared while the file lock is held once
	ratingTries      = 3
	// ratingTimeout is how long one photo's files may take before the worker goes
	// on without them: a network drive that hangs must not hold up everything else.
	ratingTimeout = 10 * time.Second
	ratingHold    = time.Second // after which a comparison lets others at the files
	// ratingStopGrace is what a running write gets to finish when a wait is stopped.
	ratingStopGrace   = 500 * time.Millisecond
	ratingStalledWait = 5 * time.Second // before a folder that hangs is tried again

	// ratingsAnnouncedKey is set once the person has seen that files are written.
	ratingsAnnouncedKey = "ratingsInXMPAnnounced"

	// untrustedAge covers the 2 second steps of the dates on exFAT: a file read
	// this soon after it changed can change again without a new size or date.
	untrustedAge = 3 * time.Second
)

var errDriveNotAnswering = userError("The drive of this folder is not answering. Try again in a moment.")

// ratingFiles is the state of the worker.
type ratingFiles struct {
	mu      sync.Mutex
	waiting map[string]waitingRating // ratings given by hand, by photo
	compare []string                 // photos of the open folder still to compare
	round   int                      // counts the comparisons started
	folder  string                   // the open folder
	photos  []string                 // and its photos
	checked time.Time                // when the open folder was last compared
	blocked map[string]bool          // folders that cannot be written
	wake    chan struct{}            // nil until the worker runs
	delay   time.Duration            // 0 means ratingDelay; tests set it
	// seen is what the files of photos with a question said when they were last
	// compared, offered what that was when the window last read the state, and
	// shown what it was when the window put the question on screen: an answer
	// covers only that.
	seen, offered, shown map[string]fileStars
	stalled              map[string]bool // folders with a disk call that has not returned

	// Set by tests only.
	timeout     time.Duration      // 0 means ratingTimeout
	beforeSync  func(photo string) // runs before the files of a photo are touched
	beforeWrite func()             // runs between reading a file and replacing it
}

// fileStars is the file of a photo as a question was about it.
type fileStars struct {
	path  string
	stars int
}

type waitingRating struct {
	due   time.Time
	tries int
	// asked is what the person had been asked about this photo when they rated
	// it. A question that arose since cannot have been answered.
	asked askedRating
}

// askedRating is the question about a photo at the moment the person answered.
type askedRating struct {
	problem string    // "" if there was none
	file    fileStars // what was on screen; zero if the question was not
}

// ratingAction is what makes a photo and its file agree.
type ratingAction int

const (
	ratingAgrees ratingAction = iota // nothing to do but to remember
	ratingWrite                      // the file takes the stars of CullSnap
	ratingTake                       // CullSnap takes the stars of the file
	ratingForget                     // the file is gone: keep the stars, forget the file
	ratingOffer                      // an older rating that no file holds: offer to save it
	ratingAsk                        // both changed: the person decides
)

// fileRating is what a sidecar says.
type fileRating struct {
	exists, rated bool
	stars         int
}

// decideRating compares the stars in CullSnap (d) with those of the file, going
// by the stars they last agreed on (b, or storage.UnknownRating). byHand says
// that the person has just given d.
func decideRating(d, b int, file fileRating, byHand bool) ratingAction {
	f := 0
	if file.exists && file.rated {
		f = file.stars
	}
	switch {
	case d == f:
		return ratingAgrees
	case byHand && !file.exists:
		return ratingWrite
	case b == storage.UnknownRating && byHand:
		if f == 0 {
			return ratingWrite
		}
		return ratingAsk
	case b == storage.UnknownRating && d == 0:
		return ratingTake
	case b == storage.UnknownRating && f == 0:
		return ratingOffer
	case b == storage.UnknownRating:
		return ratingAsk
	case !file.exists && d == b:
		return ratingForget
	case !file.exists:
		return ratingWrite
	case d == b && !file.rated:
		return ratingAsk // another program may have dropped the field
	case d == b && byHand:
		return ratingAsk // taking the file's stars would undo the key press
	case d == b:
		return ratingTake
	case f == b:
		return ratingWrite
	}
	return ratingAsk
}

// ratingSync is how the file of one photo is to be treated.
type ratingSync int

const (
	syncCompare ratingSync = iota // as the folder is compared
	syncByHand                    // the person has just rated the photo
	syncDecided                   // and had been asked which stars count
	syncOffered                   // and had been offered to save older stars
	syncUseFile                   // the person chose the stars of the file
	syncSave                      // the person chose the stars of CullSnap
)

// ratingsOn says whether the file of photo may be read and written.
func (a *App) ratingsOn(photo string) bool {
	cfg := a.config()
	if !cfg.RatingsInXMP {
		return false
	}
	// Mirrored cloud albums are below the cache, which can be emptied.
	return cfg.CacheDir == "" || !isWithin(photo, cfg.CacheDir)
}

// askedAbout returns the photos whose stars the person has been asked about. It
// is read before new stars are saved, so that no later question counts.
func (a *App) askedAbout(paths []string) map[string]askedRating {
	asked := make(map[string]askedRating)
	for _, path := range paths {
		if !a.ratingsOn(path) {
			continue
		}
		row, known, err := a.store.GetRatingSidecar(path)
		if err != nil {
			logger.Log.Warn("ratings: cannot read the database", "error", err)
			continue
		}
		if known && (row.Problem == storage.SidecarConflict || row.Problem == storage.SidecarUnsaved) {
			asked[path] = askedRating{row.Problem, a.shownRating(path)}
		}
	}
	return asked
}

// ratedByHand queues the files of photos whose stars the person has changed.
func (a *App) ratedByHand(paths []string, asked map[string]askedRating) {
	a.queueRatings(paths, func(path string, earlier *waitingRating) askedRating {
		// A rating that still waits decides what the person had been shown: a
		// correction cannot answer a question that arose since the first press.
		if earlier != nil {
			return earlier.asked
		}
		return asked[path]
	})
}

// ratedByUndo queues the files of photos whose stars an undo or redo changed. It
// answers no question, not even the one a rating still waiting would have: the
// person took stars back and did not choose between CullSnap and the file.
func (a *App) ratedByUndo(paths []string) {
	a.queueRatings(paths, func(string, *waitingRating) askedRating { return askedRating{} })
}

func (a *App) queueRatings(paths []string, answers func(path string, earlier *waitingRating) askedRating) {
	r := &a.ratingFiles
	r.mu.Lock()
	delay := r.delay
	if delay == 0 {
		delay = ratingDelay
	}
	queued := false
	for _, path := range paths {
		if !a.ratingsOn(path) {
			continue
		}
		if r.waiting == nil {
			r.waiting = make(map[string]waitingRating)
		}
		var earlier *waitingRating
		if w, ok := r.waiting[path]; ok {
			earlier = &w
		}
		r.waiting[path] = waitingRating{due: time.Now().Add(delay), asked: answers(path, earlier)}
		queued = true
	}
	r.mu.Unlock()
	if queued {
		a.wakeRatingWorker()
	}
}

// openedRatingFolder remembers the open folder and compares its files.
func (a *App) openedRatingFolder(dir string, photos []string) {
	r := &a.ratingFiles
	r.mu.Lock()
	r.folder, r.photos = filepath.Clean(dir), slices.Clone(photos)
	r.blocked = nil // a folder that could not be written is tried again
	r.compare, r.checked = nil, time.Time{}
	r.mu.Unlock()
	a.compareOpenFolder()
}

func (a *App) compareOpenFolder() {
	if !a.config().RatingsInXMP {
		return
	}
	r := &a.ratingFiles
	r.mu.Lock()
	r.compare, r.checked = slices.Clone(r.photos), time.Now()
	r.round++
	queued := len(r.compare) > 0
	r.mu.Unlock()
	if queued {
		a.wakeRatingWorker()
	}
}

// ratingFilesSwitched catches up with the setting: the open folder is compared
// when the files are on again, and the window drops its questions when they are off.
func (a *App) ratingFilesSwitched() {
	a.compareOpenFolder()
	r := &a.ratingFiles
	r.mu.Lock()
	open := r.folder
	r.mu.Unlock()
	if open != "" {
		a.emit("ratings-changed", open)
	}
}

// CheckRatingFiles compares the open folder again, as the window does when it
// gets the focus back, unless that was done a moment ago.
func (a *App) CheckRatingFiles(dirPath string) (err error) {
	_, end, err := a.begin("rating file check")
	if err != nil {
		return err
	}
	defer end(&err)
	r := &a.ratingFiles
	r.mu.Lock()
	due := r.folder == filepath.Clean(dirPath) && time.Since(r.checked) >= ratingFocusAfter
	r.mu.Unlock()
	if due {
		a.compareOpenFolder()
	}
	return nil
}

func (a *App) wakeRatingWorker() {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.wake == nil {
		wake := make(chan struct{}, 1)
		started := a.runInBackground("rating files",
			func(ctx context.Context) { a.runRatingWorker(ctx, wake) },
			func(err error) {
				logger.Log.Error("ratings: worker stopped", "error", err)
				r.mu.Lock()
				defer r.mu.Unlock()
				r.wake = nil // the next rating starts a new one
			})
		if !started {
			return
		}
		r.wake = wake
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (a *App) runRatingWorker(ctx context.Context, wake <-chan struct{}) {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	busy := false
	// Folders are listed once for a whole comparison, not once for every batch.
	listings := &ratingFolders{}
	round := 0
	for {
		wait, idle := a.nextRatingWork()
		if busy {
			wait, idle = ratingBusyWait, false
		}
		var due <-chan time.Time
		if !idle {
			timer.Reset(wait)
			due = timer.C
		}
		select {
		case <-ctx.Done():
			a.writeRatingsBeforeQuit()
			return
		case <-wake:
			continue // there may be something that is due sooner
		case <-due:
		}
		// Never behind a long copy or move: those write the waiting ratings
		// themselves before they start.
		busy = !a.locks.Files.TryLock()
		if busy {
			continue
		}
		a.emitRatingsChanged(func() []string {
			// Deferred, so that a panic cannot leave exports and moves waiting.
			defer a.locks.Files.Unlock()
			changed := a.writeRatings(ctx, a.takeWaiting(time.Now()))
			batch, current := a.takeCompare()
			if current != round {
				listings, round = &ratingFolders{}, current
			}
			compared, rest := a.compareRatings(ctx, listings, batch)
			a.compareLater(rest, current)
			return append(changed, compared...)
		}())
	}
}

// nextRatingWork says how long the worker can sleep, and whether there is
// nothing to do at all.
func (a *App) nextRatingWork() (wait time.Duration, idle bool) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.compare) > 0 {
		return 0, false
	}
	var next time.Time
	for _, w := range r.waiting {
		if next.IsZero() || w.due.Before(next) {
			next = w.due
		}
	}
	if next.IsZero() {
		return 0, true
	}
	return max(time.Until(next), 0), false
}

// takeWaiting removes the ratings that are due from the queue. The caller holds
// locks.Files, so that whoever holds it next finds none half done.
func (a *App) takeWaiting(now time.Time) map[string]waitingRating {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	due := make(map[string]waitingRating)
	for path, w := range r.waiting {
		if !w.due.After(now) {
			due[path] = w
			delete(r.waiting, path)
		}
	}
	return due
}

// takeCompare returns the next photos to compare and which comparison they are of.
func (a *App) takeCompare() (batch []string, round int) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	n := min(ratingBatch, len(r.compare))
	batch = r.compare[:n]
	r.compare = r.compare[n:]
	return batch, r.round
}

// compareLater puts back what is left of a batch, unless a new comparison has
// started meanwhile.
func (a *App) compareLater(photos []string, round int) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.round == round && len(photos) > 0 {
		r.compare = append(slices.Clone(photos), r.compare...)
	}
}

// writeWaitingRatings writes every rating that is still waiting. Exports and
// moves call it while they hold locks.Files, so that the files they take are up to
// date.
func (a *App) writeWaitingRatings(ctx context.Context) {
	a.emitRatingsChanged(a.writeRatings(ctx, a.takeWaiting(time.Now().Add(time.Hour))))
}

func (a *App) writeRatingsBeforeQuit() {
	deadline := time.Now().Add(ratingQuitLimit)
	for !a.locks.Files.TryLock() {
		if time.Now().After(deadline) {
			logger.Log.Warn("ratings: files are busy, ratings are saved at the next opening")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer a.locks.Files.Unlock()
	// The app's context has ended by now.
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	a.writeRatings(ctx, a.takeWaiting(time.Now().Add(time.Hour)))
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.waiting) > 0 {
		logger.Log.Warn("ratings: not all saved before quitting", "left", len(r.waiting))
	}
}

// ratingFolders holds the listings of one round of work. A call that was given up
// on can still be using them, hence the lock.
type ratingFolders struct {
	mu     sync.Mutex
	listed map[string]*sidecar.Folder
}

func (f *ratingFolders) of(ctx context.Context, photo string) (*sidecar.Folder, error) {
	dir := filepath.Dir(photo)
	f.mu.Lock()
	folder, ok := f.listed[dir]
	f.mu.Unlock()
	if ok {
		return folder, nil
	}
	folder, err := sidecar.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listed == nil {
		f.listed = make(map[string]*sidecar.Folder)
	}
	f.listed[dir] = folder
	return folder, nil
}

// writeRatings handles ratings given by hand and returns the photos whose stars
// or state changed. It stops when ctx ends and puts what is left back in the
// queue, for writeRatingsBeforeQuit or for the next opening.
func (a *App) writeRatings(ctx context.Context, waiting map[string]waitingRating) (changed []string) {
	folders := &ratingFolders{}
	for photo, w := range waiting {
		if ctx.Err() != nil {
			a.putBack(photo, w)
			continue
		}
		updated, again, waits := a.syncBounded(ctx, folders, photo, byHand(w), w.asked.file)
		if updated {
			changed = append(changed, photo)
		}
		switch {
		case waits:
			// The newest stars stay queued until the folder answers again.
			w.due = time.Now().Add(ratingStalledWait)
			a.putBack(photo, w)
		case again && ctx.Err() != nil:
			a.putBack(photo, w)
		case again && w.tries+1 < ratingTries:
			w.tries++
			w.due = time.Now().Add(ratingBusyWait)
			a.putBack(photo, w)
		case again:
			// Or the stars would be shown as saved.
			logger.Log.Warn("ratings: the file kept changing, not saved", "photo", photo)
			if a.markRatingFailed(photo) {
				changed = append(changed, photo)
			}
		}
	}
	return changed
}

// markRatingFailed records that the stars of a photo are not in its file.
func (a *App) markRatingFailed(photo string) bool {
	old, known, err := a.store.GetRatingSidecar(photo)
	if err != nil {
		logger.Log.Error("ratings: cannot read the database", "error", err)
		return false
	}
	if !known {
		old = storage.RatingSidecar{PhotoPath: photo, Rating: storage.UnknownRating}
	}
	failed := old
	failed.Problem, failed.Modified = storage.SidecarFailed, 0
	return a.remember(old, known, failed)
}

// syncBounded is syncRating, given up on when the disk does not answer in time or
// ctx ends. The call goes on by itself, and its folder is left alone until it has
// returned. The caller holds locks.Files.
func (a *App) syncBounded(ctx context.Context, folders *ratingFolders, photo string, how ratingSync, answered fileStars) (changed, again, waits bool) {
	if !a.ratingsOn(photo) {
		return false, false, false
	}
	r := &a.ratingFiles
	dir := filepath.Dir(photo)
	r.mu.Lock()
	stalled, timeout, before := r.stalled[dir], r.timeout, r.beforeSync
	r.mu.Unlock()
	if stalled {
		return how != syncCompare && a.markRatingFailed(photo), false, true
	}
	if timeout == 0 {
		timeout = ratingTimeout
	}

	type result struct{ changed, again bool }
	finished := make(chan result, 1)
	var done, abandoned bool // guarded by r.mu
	callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer cancel()
		var res result
		// A panic is logged by Do and leaves the result empty.
		_ = safely.Do("rating file", func() error {
			if before != nil {
				before(photo)
			}
			res.changed, res.again = a.syncRating(callCtx, folders, photo, how, answered)
			return nil
		})
		r.mu.Lock()
		done = true
		late := abandoned
		if late {
			delete(r.stalled, dir)
		}
		r.mu.Unlock()
		finished <- res
		if late && res.changed {
			a.emitRatingsChanged([]string{photo})
		}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	gaveUp := false
	select {
	case res := <-finished:
		return res.changed, res.again, false
	case <-ctx.Done():
		select {
		case res := <-finished:
			return res.changed, res.again, false
		case <-time.After(ratingStopGrace):
		}
	case <-timer.C:
		gaveUp = true
	}
	r.mu.Lock()
	if done {
		r.mu.Unlock()
		res := <-finished
		return res.changed, res.again, false
	}
	abandoned = true
	if r.stalled == nil {
		r.stalled = make(map[string]bool)
	}
	r.stalled[dir] = true
	r.mu.Unlock()
	cancel()
	if !gaveUp {
		return false, true, false
	}
	logger.Log.Warn("ratings: the disk does not answer", "photo", photo, "after", timeout)
	return how != syncCompare && a.markRatingFailed(photo), false, true
}

// ratingDriveStalled says whether a call for a folder below dir has not returned.
// Its files must not move until it has.
func (a *App) ratingDriveStalled(dir string) bool {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	dir = filepath.Clean(dir)
	for stalled := range r.stalled {
		if stalled == dir || isWithin(stalled, dir) {
			return true
		}
	}
	return false
}

// putBack queues a rating again, unless the photo has been rated since.
func (a *App) putBack(photo string, w waitingRating) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, newer := r.waiting[photo]; !newer {
		if r.waiting == nil {
			r.waiting = make(map[string]waitingRating)
		}
		r.waiting[photo] = w
	}
}

func byHand(w waitingRating) ratingSync {
	switch w.asked.problem {
	case storage.SidecarConflict:
		return syncDecided
	case storage.SidecarUnsaved:
		return syncOffered
	}
	return syncByHand
}

// compareRatings compares the files of photos and returns those whose stars or
// state changed. It stops after ratingHold and returns the photos it has not
// reached, so that an export or move gets its turn.
func (a *App) compareRatings(ctx context.Context, folders *ratingFolders, photos []string) (changed, rest []string) {
	start := time.Now()
	for i, photo := range photos {
		if ctx.Err() != nil {
			break
		}
		if i > 0 && time.Since(start) > ratingHold {
			return changed, photos[i:]
		}
		if updated, _, _ := a.syncBounded(ctx, folders, photo, syncCompare, fileStars{}); updated {
			changed = append(changed, photo)
		}
	}
	return changed, nil
}

// syncRating makes one photo and its file agree. The caller holds locks.Files. It
// reports whether the window has something new to show, and whether to try again
// because the file changed while it was handled.
func (a *App) syncRating(ctx context.Context, folders *ratingFolders, photo string, how ratingSync, answered fileStars) (changed, again bool) {
	if !a.ratingsOn(photo) {
		return false, false
	}
	// A photo that was moved or unplugged keeps what is remembered about it.
	if _, err := os.Stat(photo); err != nil {
		logger.Log.Debug("ratings: the photo is not there", "photo", photo, "error", err)
		return false, false
	}
	old, known, err := a.store.GetRatingSidecar(photo)
	if err != nil {
		logger.Log.Error("ratings: cannot read the database", "error", err)
		return false, false
	}
	if !known {
		old = storage.RatingSidecar{PhotoPath: photo, Rating: storage.UnknownRating}
	}
	d, err := a.store.GetRating(photo)
	if err != nil {
		logger.Log.Error("ratings: cannot read the database", "error", err)
		return false, false
	}
	fail := func(err error) (bool, bool) {
		if errors.Is(err, sidecar.ErrNoPhoto) || errors.Is(err, fs.ErrNotExist) {
			logger.Log.Debug("ratings: the photo is not there", "photo", photo, "error", err)
			return false, false
		}
		logger.Log.Warn("ratings: not saved", "photo", photo, "stars", d, "error", err)
		failed := old
		failed.Problem, failed.Modified = storage.SidecarFailed, 0
		return a.remember(old, known, failed), false
	}

	folder, err := folders.of(ctx, photo)
	if err != nil {
		if ctx.Err() != nil {
			return false, true
		}
		return fail(err)
	}
	path, err := folder.Locate(photo)
	if err != nil {
		return fail(err)
	}
	// What was agreed with another file says nothing about this one.
	agreed := old.Rating
	if known && old.SidecarPath != path {
		agreed = storage.UnknownRating
	}
	// An unchanged file says what it said before, so it need not be read.
	if how == syncCompare && known && old.Problem == "" && old.Modified != 0 && old.SidecarPath == path && d == old.Rating {
		if info, statErr := os.Lstat(path); statErr == nil && info.Size() == old.Size && info.ModTime().UnixNano() == old.Modified {
			return false, false
		}
	}
	file, err := folder.Read(photo)
	if err != nil {
		return fail(err)
	}
	f, rated, err := file.Rating()
	if err != nil {
		return fail(err)
	}

	current := fileStars{path, f}
	// Another program has given the file other stars since the question, so the
	// answer was not about them.
	// A key press that decides a question is such an answer too.
	outdated := (how == syncUseFile || how == syncSave || how == syncDecided) &&
		old.Problem == storage.SidecarConflict && d != f && f != 0 && current != answered

	// Given up on: whoever did may have moved the files since.
	if ctx.Err() != nil {
		return false, true
	}
	hand := how == syncByHand || how == syncDecided || how == syncOffered
	var action ratingAction
	switch {
	case outdated:
		action = ratingAsk
	case how == syncUseFile && !file.Exists:
		action = ratingForget // no file, no stars to use: keep these
	case how == syncUseFile && !rated:
		action = ratingForget // the file says nothing: keep these
	case how == syncUseFile:
		action = ratingTake
	case how == syncSave && old.Problem == storage.SidecarConflict,
		how == syncDecided && old.Problem == storage.SidecarConflict:
		action = ratingWrite
	case how == syncSave, how == syncOffered:
		// The offer was made for a photo whose file holds no stars.
		action = ratingAsk
		if f == 0 || f == d {
			action = ratingWrite
		}
	case how == syncByHand && old.Problem == storage.SidecarConflict && d != f:
		action = ratingAsk // the question is newer than the key press
	default:
		action = decideRating(d, agreed, fileRating{file.Exists, rated, f}, hand)
	}

	now := remembered(photo, &file, f)
	switch action {
	case ratingAgrees:
		if !file.Exists {
			return a.forget(old, known), false
		}
		return a.remember(old, known, now), false

	case ratingForget:
		return a.forget(old, known), false

	case ratingTake:
		taken, err := a.store.TakeRating(photo, d, f)
		if err != nil {
			logger.Log.Error("ratings: cannot save the rating of the file", "photo", photo, "error", err)
			return false, false
		}
		if !taken {
			return false, true
		}
		logger.Log.Info("ratings: took the stars of the file", "photo", photo, "stars", f, "replaced", d)
		a.remember(old, known, now)
		return f != d, false

	case ratingOffer, ratingAsk:
		// The window reads the question again when the file says something else,
		// also the first time after a start.
		news := a.sawRating(photo, current)
		now.Rating, now.Modified = agreed, 0
		now.Problem = storage.SidecarConflict
		if action == ratingOffer {
			now.Problem = storage.SidecarUnsaved
		}
		return a.remember(old, known, now) || news, false
	}

	if a.ratingFolderBlocked(photo) {
		return fail(errors.New("the folder cannot be written"))
	}
	a.ratingFiles.mu.Lock()
	beforeWrite := a.ratingFiles.beforeWrite
	a.ratingFiles.mu.Unlock()
	if beforeWrite != nil {
		beforeWrite()
	}
	written, err := folder.Write(ctx, photo, f, d)
	switch {
	case errors.Is(err, sidecar.ErrChanged), errors.Is(err, context.Canceled):
		return false, true
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		a.blockRatingFolder(photo)
		return fail(err)
	case err != nil:
		return fail(err)
	}
	logger.Log.Debug("ratings: file agrees", "photo", photo, "stars", d, "replaced", f)
	if !written.Exists {
		return a.forget(old, known), false
	}
	// What Write returns is what we wrote. Reading again could find another
	// program's save and take it for ours.
	return a.remember(old, known, remembered(photo, &written, d)), false
}

// sawRating records what a file said when its photo got or kept a question, and
// reports whether that is news.
func (a *App) sawRating(photo string, file fileStars) bool {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = make(map[string]fileStars)
	}
	earlier, ok := r.seen[photo]
	r.seen[photo] = file
	return !ok || earlier != file
}

// shownRating is what the file of a photo said in the question on screen.
func (a *App) shownRating(photo string) fileStars {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shown[photo]
}

// ShownRatingQuestion records that the window has put the question about the
// differing stars of a folder on screen. Reading the state is not that: another
// message can be in its place.
func (a *App) ShownRatingQuestion(dirPath string) (err error) {
	_, end, err := a.begin("rating question shown")
	if err != nil {
		return err
	}
	defer end(&err)
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shown == nil {
		r.shown = make(map[string]fileStars)
	}
	dir := filepath.Clean(dirPath)
	for photo, file := range r.offered {
		if isWithin(photo, dir) {
			r.shown[photo] = file
		}
	}
	return nil
}

// remembered is the row for a file that says stars.
func remembered(photo string, file *sidecar.File, stars int) storage.RatingSidecar {
	row := storage.RatingSidecar{PhotoPath: photo, SidecarPath: file.Path, Rating: stars, Size: file.Size}
	if file.Exists && time.Since(file.ModTime) >= untrustedAge {
		row.Modified = file.ModTime.UnixNano()
	}
	return row
}

// remember saves a row and reports whether what the window shows changed.
func (a *App) remember(old storage.RatingSidecar, known bool, row storage.RatingSidecar) bool {
	if row.Problem != storage.SidecarConflict {
		a.closeRatingQuestion(row.PhotoPath)
	}
	if known && row == old {
		return false
	}
	if err := a.store.SaveRatingSidecar(row); err != nil {
		logger.Log.Error("ratings: cannot save to the database", "error", err)
		return false
	}
	return !known || row.Problem != old.Problem
}

// closeRatingQuestion drops what was on screen about a photo once there is no
// question. The same stars in a later conflict have not been seen.
func (a *App) closeRatingQuestion(photo string) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.offered, photo)
	delete(r.shown, photo)
}

func (a *App) forget(old storage.RatingSidecar, known bool) bool {
	a.closeRatingQuestion(old.PhotoPath)
	if !known {
		return false
	}
	if err := a.store.DeleteRatingSidecar(old.PhotoPath); err != nil {
		logger.Log.Error("ratings: cannot save to the database", "error", err)
		return false
	}
	return true
}

func (a *App) ratingFolderBlocked(photo string) bool {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.blocked[filepath.Dir(photo)]
}

func (a *App) blockRatingFolder(photo string) {
	r := &a.ratingFiles
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.blocked == nil {
		r.blocked = make(map[string]bool)
	}
	r.blocked[filepath.Dir(photo)] = true
}

// emitRatingsChanged tells the window which folder to load the ratings of again.
func (a *App) emitRatingsChanged(photos []string) {
	if len(photos) == 0 {
		return
	}
	r := &a.ratingFiles
	r.mu.Lock()
	open := r.folder
	r.mu.Unlock()
	folders := make(map[string]bool)
	for _, photo := range photos {
		dir := filepath.Dir(photo)
		if open != "" && isWithin(photo, open) {
			dir = open
		}
		folders[dir] = true
	}
	for dir := range folders {
		a.emit("ratings-changed", dir)
	}
}

// RatingFiles says how the .xmp files of a folder's photos stand. Photos without
// an entry have nothing to say.
type RatingFiles struct {
	Saved    int               `json:"saved"`
	Waiting  int               `json:"waiting"`
	Failed   int               `json:"failed"`
	ToDecide int               `json:"toDecide"`
	Unsaved  int               `json:"unsaved"`  // older ratings that no file holds
	Photos   map[string]string `json:"photos"`   // "saved", "waiting", "failed", "conflict" or "unsaved"
	Announce bool              `json:"announce"` // the person has not yet been told that files are written
}

// GetRatingFiles returns the state of the rating files below a folder.
func (a *App) GetRatingFiles(dirPath string) (_ *RatingFiles, err error) {
	_, end, err := a.begin("rating file state")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	result := &RatingFiles{Photos: map[string]string{}}
	if !a.config().RatingsInXMP {
		return result, nil
	}
	announced, err := a.store.GetConfig(ratingsAnnouncedKey)
	if err != nil {
		logger.Log.Warn("ratings: cannot read the database", "error", err)
	}
	result.Announce = announced == ""
	dir := filepath.Clean(dirPath)
	rows, err := a.store.GetRatingSidecarsInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the state of the rating files: %w", err)
	}
	for _, row := range rows {
		state := row.Problem
		if state == "" {
			state = "saved"
		} else if _, err := os.Lstat(row.PhotoPath); errors.Is(err, fs.ErrNotExist) {
			continue // moved or deleted: nothing left to decide
		}
		result.Photos[row.PhotoPath] = state
	}
	r := &a.ratingFiles
	r.mu.Lock()
	for photo, state := range result.Photos {
		if seen, ok := r.seen[photo]; ok && state == storage.SidecarConflict {
			if r.offered == nil {
				r.offered = make(map[string]fileStars)
			}
			r.offered[photo] = seen
		}
	}
	for photo := range r.waiting {
		if isWithin(photo, dir) {
			result.Photos[photo] = "waiting"
		}
	}
	r.mu.Unlock()
	for _, state := range result.Photos {
		switch state {
		case "saved":
			result.Saved++
		case "waiting":
			result.Waiting++
		case storage.SidecarFailed:
			result.Failed++
		case storage.SidecarConflict:
			result.ToDecide++
		case storage.SidecarUnsaved:
			result.Unsaved++
		}
	}
	return result, nil
}

// AnnouncedRatingFiles records that the person has been told about the files.
func (a *App) AnnouncedRatingFiles() (err error) {
	_, end, err := a.begin("rating file notice")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.store.SetConfig(ratingsAnnouncedKey, "true"); err != nil {
		return fmt.Errorf("failed to save that the notice was seen: %w", err)
	}
	return nil
}

// ResolveRatings settles every photo below a folder whose stars differ from its
// file, with the stars of the files or with those of CullSnap.
func (a *App) ResolveRatings(dirPath string, useFiles bool) (err error) {
	_, end, err := a.begin("rating file decision")
	if err != nil {
		return err
	}
	defer end(&err)
	how := syncSave
	if useFiles {
		how = syncUseFile
	}
	return a.settleRatings(dirPath, storage.SidecarConflict, how)
}

// SaveOlderRatings writes the files for the ratings of a folder that were given
// before CullSnap saved them in files.
func (a *App) SaveOlderRatings(dirPath string) (err error) {
	_, end, err := a.begin("saving older ratings")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.settleRatings(dirPath, storage.SidecarUnsaved, syncSave)
}

func (a *App) settleRatings(dirPath, problem string, how ratingSync) error {
	rows, err := a.store.GetRatingSidecarsInDirectory(filepath.Clean(dirPath))
	if err != nil {
		return fmt.Errorf("failed to find the photos to settle: %w", err)
	}
	// What was on screen when the person answered, before any wait.
	answered := make(map[string]fileStars, len(rows))
	for _, row := range rows {
		answered[row.PhotoPath] = a.shownRating(row.PhotoPath)
	}
	ctx := a.appContext()
	if err := a.locks.Files.LockContext(ctx); err != nil {
		return fmt.Errorf("failed to wait for the files: %w", err)
	}
	defer a.locks.Files.Unlock()
	a.writeWaitingRatings(ctx)
	folders := &ratingFolders{}
	var changed []string
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		// Rating it by hand meanwhile has settled it.
		now, known, err := a.store.GetRatingSidecar(row.PhotoPath)
		if err != nil || !known || now.Problem != problem {
			continue
		}
		a.syncBounded(ctx, folders, row.PhotoPath, how, answered[row.PhotoPath])
		// Also a photo that is asked about again: the window has to read the new
		// question before an answer can cover it.
		changed = append(changed, row.PhotoPath)
	}
	a.emitRatingsChanged(changed)
	return nil
}
