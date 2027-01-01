// Package ratings keeps star ratings in .xmp files beside the photos as well as
// in the database, and asks the person when the two differ.
package ratings

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/safely"
	"cullsnap/internal/sidecar"
	"cullsnap/internal/storage"
	"cullsnap/internal/work"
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

// The database is written first and never waits for the photos' disk. One worker
// then makes .xmp file and database agree, going by what the file said when they
// last did. There is no list that could be lost: what a crash or unplugged drive
// left unsaved is found by the same comparison when the folder is opened again.

const (
	ratingDelay      = 400 * time.Millisecond // after the last change of a photo
	ratingBusyWait   = time.Second            // while files are exported or moved
	ratingQuitLimit  = 2 * time.Second
	ratingFocusAfter = 30 * time.Second
	ratingBatch      = 50 // photos compared while the file lock is held once
	ratingTries      = 3
	// A network drive that hangs must not hold up everything else.
	ratingTimeout = 10 * time.Second
	ratingHold    = time.Second // after which a comparison lets others at the files
	// ratingStopGrace is what a running write gets to finish when a wait is stopped.
	ratingStopGrace   = 500 * time.Millisecond
	ratingStalledWait = 5 * time.Second // before a folder that hangs is tried again

	// AnnouncedKey is the setting set once the person knows that files are written.
	AnnouncedKey = "ratingsInXMPAnnounced"

	// exFAT dates have 2 second steps: a file read this soon after a change can
	// change again without a new size or date.
	untrustedAge = 3 * time.Second
)

// ErrDriveNotAnswering: a call for a drive of the folder has not returned, see
// DriveStalled.
var ErrDriveNotAnswering = userError("The drive of this folder is not answering. Try again in a moment.")

// userError is shown to the person as it stands, so it is written as a sentence.
type userError string

func (e userError) Error() string { return string(e) }

// UserMessage marks the error as one to show as it is.
func (e userError) UserMessage() string { return string(e) }

// Settings is what the person has chosen about rating files.
type Settings struct {
	Enabled  bool   // the files are read and written
	CacheDir string // nothing below it gets a file, "" if there is no cache
}

// Store is what the service needs of the database.
type Store interface {
	GetRating(path string) (int, error)
	TakeRating(path string, from, to int) (bool, error)
	GetRatingSidecar(path string) (storage.RatingSidecar, bool, error)
	GetRatingSidecarsInDirectory(dirPath string) ([]storage.RatingSidecar, error)
	SaveRatingSidecar(row storage.RatingSidecar) error
	DeleteRatingSidecar(path string) error
	GetConfig(key string) (string, error)
	SetConfig(key, value string) error
}

// Deps is what a Service works with.
type Deps struct {
	Store Store
	// Shared with whoever moves or copies files, so that a file is never written
	// while it moves.
	Locks    *photofiles.Locks
	Host     *work.Host
	Settings func() Settings // read each time, since the person can change them

	// Set by tests only; a zero Delay or Timeout means the usual.
	Delay      time.Duration
	Timeout    time.Duration
	BeforeSync func(photo string)
}

// Service keeps ratings and their files agreeing. Safe for concurrent use.
type Service struct {
	store    Store
	locks    *photofiles.Locks
	host     *work.Host
	settings func() Settings

	mu      sync.Mutex               // guards all that follows
	waiting map[string]waitingRating // ratings given by hand, by photo
	compare []string                 // photos of the open folder still to compare
	round   int                      // counts the comparisons started
	folder  string
	photos  []string
	checked time.Time       // when the open folder was last compared
	blocked map[string]bool // folders that cannot be written
	wake    chan struct{}   // nil until the worker runs
	delay   time.Duration   // 0 means ratingDelay
	// seen is what the files of photos with a question last said, offered that when
	// the window last read the state, and shown that when it put the question on
	// screen: an answer covers only that.
	seen, offered, shown map[string]fileStars
	stalled              map[string]bool // folders with a disk call that has not returned

	timeout    time.Duration      // 0 means ratingTimeout
	beforeSync func(photo string) // runs before the files of a photo are touched
	// beforeWrite runs between reading a file and replacing it. Tests only.
	beforeWrite func()
}

// New returns a service. Its worker starts with the first work there is.
func New(d Deps) *Service {
	return &Service{
		store: d.Store, locks: d.Locks, host: d.Host, settings: d.Settings,
		delay: d.Delay, timeout: d.Timeout, beforeSync: d.BeforeSync,
	}
}

type fileStars struct {
	path  string
	stars int
}

type waitingRating struct {
	due   time.Time
	tries int
	// what the person had been asked when they rated; a later question cannot have
	// been answered
	asked Asked
}

// Asked is the question about a photo at the moment the person answered.
type Asked struct {
	problem string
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

// decideRating compares CullSnap's stars (d) with the file's, going by those
// they last agreed on (b, or storage.UnknownRating). byHand: d was just given.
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
	syncCompare ratingSync = iota
	syncByHand
	syncDecided
	syncOffered
	syncUseFile // the person chose the stars of the file
	syncSave    // the person chose the stars of CullSnap
)

// enabledFor says whether the file of photo may be read and written.
func (s *Service) enabledFor(photo string) bool {
	set := s.settings()
	if !set.Enabled {
		return false
	}
	// Mirrored cloud albums are below the cache, which can be emptied.
	return set.CacheDir == "" || !photofiles.IsWithin(photo, set.CacheDir)
}

// AskedAbout returns the photos whose stars the person has been asked about,
// read before new stars are saved so that no later question counts.
func (s *Service) AskedAbout(paths []string) map[string]Asked {
	asked := make(map[string]Asked)
	for _, path := range paths {
		if !s.enabledFor(path) {
			continue
		}
		row, known, err := s.store.GetRatingSidecar(path)
		if err != nil {
			logger.Log.Warn("ratings: cannot read the database", "error", err)
			continue
		}
		if known && (row.Problem == storage.SidecarConflict || row.Problem == storage.SidecarUnsaved) {
			asked[path] = Asked{row.Problem, s.shownOf(path)}
		}
	}
	return asked
}

// RatedByHand queues the files of photos whose stars the person has changed.
func (s *Service) RatedByHand(paths []string, asked map[string]Asked) {
	s.queue(paths, func(path string, earlier *waitingRating) Asked {
		// A waiting rating decides what had been shown: a correction cannot answer a
		// question that arose since the first press.
		if earlier != nil {
			return earlier.asked
		}
		return asked[path]
	})
}

// RatedByUndo queues the files of photos whose stars an undo or redo changed. It
// answers no question, not even a waiting rating's: taking stars back is no
// choice between CullSnap and the file.
func (s *Service) RatedByUndo(paths []string) {
	s.queue(paths, func(string, *waitingRating) Asked { return Asked{} })
}

func (s *Service) queue(paths []string, answers func(path string, earlier *waitingRating) Asked) {
	s.mu.Lock()
	delay := s.delay
	if delay == 0 {
		delay = ratingDelay
	}
	queued := false
	for _, path := range paths {
		if !s.enabledFor(path) {
			continue
		}
		if s.waiting == nil {
			s.waiting = make(map[string]waitingRating)
		}
		var earlier *waitingRating
		if w, ok := s.waiting[path]; ok {
			earlier = &w
		}
		s.waiting[path] = waitingRating{due: time.Now().Add(delay), asked: answers(path, earlier)}
		queued = true
	}
	s.mu.Unlock()
	if queued {
		s.wakeWorker()
	}
}

// OpenedFolder remembers the open folder and compares its files.
func (s *Service) OpenedFolder(dir string, photos []string) {
	s.mu.Lock()
	s.folder, s.photos = filepath.Clean(dir), slices.Clone(photos)
	s.blocked = nil // a folder that could not be written is tried again
	s.compare, s.checked = nil, time.Time{}
	s.mu.Unlock()
	s.compareOpenFolder()
}

func (s *Service) compareOpenFolder() {
	if !s.settings().Enabled {
		return
	}
	s.mu.Lock()
	s.compare, s.checked = slices.Clone(s.photos), time.Now()
	s.round++
	queued := len(s.compare) > 0
	s.mu.Unlock()
	if queued {
		s.wakeWorker()
	}
}

// FilesSwitched catches up with the setting: on, the open folder is compared;
// off, the window drops its questions.
func (s *Service) FilesSwitched() {
	s.compareOpenFolder()
	s.mu.Lock()
	open := s.folder
	s.mu.Unlock()
	if open != "" {
		s.host.Emit("ratings-changed", open)
	}
}

// Check compares the open folder again, as on focus, unless just done.
func (s *Service) Check(dirPath string) {
	s.mu.Lock()
	due := s.folder == filepath.Clean(dirPath) && time.Since(s.checked) >= ratingFocusAfter
	s.mu.Unlock()
	if due {
		s.compareOpenFolder()
	}
}

func (s *Service) wakeWorker() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wake == nil {
		wake := make(chan struct{}, 1)
		started := s.host.Go("rating files",
			func(ctx context.Context) { s.runWorker(ctx, wake) },
			func(err error) {
				logger.Log.Error("ratings: worker stopped", "error", err)
				s.mu.Lock()
				defer s.mu.Unlock()
				s.wake = nil // the next rating starts a new one
			})
		if !started {
			return
		}
		s.wake = wake
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) runWorker(ctx context.Context, wake <-chan struct{}) {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	busy := false
	listings := &folderCache{}
	round := 0
	for {
		wait, idle := s.nextWork()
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
			s.writeBeforeQuit()
			return
		case <-wake:
			continue // there may be something that is due sooner
		case <-due:
		}
		// Never behind a long copy or move: those write the waiting ratings themselves.
		busy = !s.locks.Files.TryLock()
		if busy {
			continue
		}
		s.emitChanged(func() []string {
			// Deferred, so that a panic cannot leave exports and moves waiting.
			defer s.locks.Files.Unlock()
			changed := s.write(ctx, s.takeWaiting(time.Now()))
			batch, current := s.takeCompare()
			if current != round {
				listings, round = &folderCache{}, current
			}
			compared, rest := s.compareSome(ctx, listings, batch)
			s.compareLater(rest, current)
			return append(changed, compared...)
		}())
	}
}

func (s *Service) nextWork() (wait time.Duration, idle bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.compare) > 0 {
		return 0, false
	}
	var next time.Time
	for _, w := range s.waiting {
		if next.IsZero() || w.due.Before(next) {
			next = w.due
		}
	}
	if next.IsZero() {
		return 0, true
	}
	return max(time.Until(next), 0), false
}

// takeWaiting removes the due ratings from the queue. The caller holds
// locks.Files, so that its next holder finds none half done.
func (s *Service) takeWaiting(now time.Time) map[string]waitingRating {
	s.mu.Lock()
	defer s.mu.Unlock()
	due := make(map[string]waitingRating)
	for path, w := range s.waiting {
		if !w.due.After(now) {
			due[path] = w
			delete(s.waiting, path)
		}
	}
	return due
}

func (s *Service) takeCompare() (batch []string, round int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := min(ratingBatch, len(s.compare))
	batch = s.compare[:n]
	s.compare = s.compare[n:]
	return batch, s.round
}

func (s *Service) compareLater(photos []string, round int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.round == round && len(photos) > 0 {
		s.compare = append(slices.Clone(photos), s.compare...)
	}
}

// WriteWaiting writes every waiting rating. Exports and moves call it while
// holding locks.Files, so that the files they take are up to date.
func (s *Service) WriteWaiting(ctx context.Context) {
	s.emitChanged(s.write(ctx, s.takeWaiting(time.Now().Add(time.Hour))))
}

func (s *Service) writeBeforeQuit() {
	deadline := time.Now().Add(ratingQuitLimit)
	for !s.locks.Files.TryLock() {
		if time.Now().After(deadline) {
			logger.Log.Warn("ratings: files are busy, ratings are saved at the next opening")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer s.locks.Files.Unlock()
	// The app's context has ended by now.
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	s.write(ctx, s.takeWaiting(time.Now().Add(time.Hour)))
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.waiting) > 0 {
		logger.Log.Warn("ratings: not all saved before quitting", "left", len(s.waiting))
	}
}

// folderCache holds one round's listings. A given up call can still use them,
// hence the lock.
type folderCache struct {
	mu     sync.Mutex
	listed map[string]*sidecar.Folder
}

func (f *folderCache) of(ctx context.Context, photo string) (*sidecar.Folder, error) {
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

// write handles ratings given by hand and returns the photos that changed. When
// ctx ends, the rest goes back in the queue.
func (s *Service) write(ctx context.Context, waiting map[string]waitingRating) (changed []string) {
	folders := &folderCache{}
	for photo, w := range waiting {
		if ctx.Err() != nil {
			s.putBack(photo, w)
			continue
		}
		updated, again, waits := s.syncBounded(ctx, folders, photo, byHand(w), w.asked.file)
		if updated {
			changed = append(changed, photo)
		}
		switch {
		case waits:
			// The newest stars stay queued until the folder answers again.
			w.due = time.Now().Add(ratingStalledWait)
			s.putBack(photo, w)
		case again && ctx.Err() != nil:
			s.putBack(photo, w)
		case again && w.tries+1 < ratingTries:
			w.tries++
			w.due = time.Now().Add(ratingBusyWait)
			s.putBack(photo, w)
		case again:
			// Without this the stars would show as saved.
			logger.Log.Warn("ratings: the file kept changing, not saved", "photo", photo)
			if s.markFailed(photo) {
				changed = append(changed, photo)
			}
		}
	}
	return changed
}

func (s *Service) markFailed(photo string) bool {
	old, known, err := s.store.GetRatingSidecar(photo)
	if err != nil {
		logger.Log.Error("ratings: cannot read the database", "error", err)
		return false
	}
	if !known {
		old = storage.RatingSidecar{PhotoPath: photo, Rating: storage.UnknownRating}
	}
	failed := old
	failed.Problem, failed.Modified = storage.SidecarFailed, 0
	return s.remember(old, known, failed)
}

// syncBounded is sync, given up on when the disk is too slow or ctx ends. The
// call goes on, and its folder is left alone until it returns. The caller holds
// locks.Files.
func (s *Service) syncBounded(ctx context.Context, folders *folderCache, photo string, how ratingSync, answered fileStars) (changed, again, waits bool) {
	if !s.enabledFor(photo) {
		return false, false, false
	}
	dir := filepath.Dir(photo)
	s.mu.Lock()
	stalled, timeout, before := s.stalled[dir], s.timeout, s.beforeSync
	s.mu.Unlock()
	if stalled {
		return how != syncCompare && s.markFailed(photo), false, true
	}
	if timeout == 0 {
		timeout = ratingTimeout
	}

	type result struct{ changed, again bool }
	finished := make(chan result, 1)
	var done, abandoned bool // guarded by s.mu
	callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer cancel()
		var res result
		_ = safely.Do("rating file", func() error {
			if before != nil {
				before(photo)
			}
			res.changed, res.again = s.sync(callCtx, folders, photo, how, answered)
			return nil
		})
		s.mu.Lock()
		done = true
		late := abandoned
		if late {
			delete(s.stalled, dir)
		}
		s.mu.Unlock()
		finished <- res
		if late && res.changed {
			s.emitChanged([]string{photo})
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
	s.mu.Lock()
	if done {
		s.mu.Unlock()
		res := <-finished
		return res.changed, res.again, false
	}
	abandoned = true
	if s.stalled == nil {
		s.stalled = make(map[string]bool)
	}
	s.stalled[dir] = true
	s.mu.Unlock()
	cancel()
	if !gaveUp {
		return false, true, false
	}
	logger.Log.Warn("ratings: the disk does not answer", "photo", photo, "after", timeout)
	return how != syncCompare && s.markFailed(photo), false, true
}

// DriveStalled reports a call below dir that has not returned. Its files must
// not move until it has.
func (s *Service) DriveStalled(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir = filepath.Clean(dir)
	for stalled := range s.stalled {
		if stalled == dir || photofiles.IsWithin(stalled, dir) {
			return true
		}
	}
	return false
}

func (s *Service) putBack(photo string, w waitingRating) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, newer := s.waiting[photo]; !newer {
		if s.waiting == nil {
			s.waiting = make(map[string]waitingRating)
		}
		s.waiting[photo] = w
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

// CompareNow compares photos with the database. The caller holds locks.Files.
func (s *Service) CompareNow(ctx context.Context, photos []string) {
	s.compareSome(ctx, &folderCache{}, photos)
}

// compareSome returns the photos that changed. It stops after ratingHold, so
// that an export or move gets its turn, and returns those not reached.
func (s *Service) compareSome(ctx context.Context, folders *folderCache, photos []string) (changed, rest []string) {
	start := time.Now()
	for i, photo := range photos {
		if ctx.Err() != nil {
			break
		}
		if i > 0 && time.Since(start) > ratingHold {
			return changed, photos[i:]
		}
		if updated, _, _ := s.syncBounded(ctx, folders, photo, syncCompare, fileStars{}); updated {
			changed = append(changed, photo)
		}
	}
	return changed, nil
}

// sync makes one photo and its file agree; the caller holds locks.Files. It
// reports whether the window has news, and whether to retry because the file
// changed meanwhile.
func (s *Service) sync(ctx context.Context, folders *folderCache, photo string, how ratingSync, answered fileStars) (changed, again bool) {
	if !s.enabledFor(photo) {
		return false, false
	}
	// A photo that was moved or unplugged keeps what is remembered about it.
	if _, err := os.Stat(photo); err != nil {
		logger.Log.Debug("ratings: the photo is not there", "photo", photo, "error", err)
		return false, false
	}
	old, known, err := s.store.GetRatingSidecar(photo)
	if err != nil {
		logger.Log.Error("ratings: cannot read the database", "error", err)
		return false, false
	}
	if !known {
		old = storage.RatingSidecar{PhotoPath: photo, Rating: storage.UnknownRating}
	}
	d, err := s.store.GetRating(photo)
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
		return s.remember(old, known, failed), false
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
	// The file got other stars since the question, so the answer, or key press
	// deciding it, was not about them.
	outdated := (how == syncUseFile || how == syncSave || how == syncDecided) &&
		old.Problem == storage.SidecarConflict && d != f && f != 0 && current != answered

	// Given up on: the files may have moved since.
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
	// syncOffered asks too: the offer was made when the file had no stars.
	case how == syncSave, how == syncOffered:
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
			return s.forget(old, known), false
		}
		return s.remember(old, known, now), false

	case ratingForget:
		return s.forget(old, known), false

	case ratingTake:
		taken, err := s.store.TakeRating(photo, d, f)
		if err != nil {
			logger.Log.Error("ratings: cannot save the rating of the file", "photo", photo, "error", err)
			return false, false
		}
		if !taken {
			return false, true
		}
		logger.Log.Info("ratings: took the stars of the file", "photo", photo, "stars", f, "replaced", d)
		s.remember(old, known, now)
		return f != d, false

	case ratingOffer, ratingAsk:
		// News when the file says something else, also the first time after a start:
		// the window then reads the question again.
		news := s.saw(photo, current)
		now.Rating, now.Modified = agreed, 0
		now.Problem = storage.SidecarConflict
		if action == ratingOffer {
			now.Problem = storage.SidecarUnsaved
		}
		return s.remember(old, known, now) || news, false
	}

	if s.folderBlocked(photo) {
		return fail(errors.New("the folder cannot be written"))
	}
	s.mu.Lock()
	beforeWrite := s.beforeWrite
	s.mu.Unlock()
	if beforeWrite != nil {
		beforeWrite()
	}
	written, err := folder.Write(ctx, photo, f, d)
	switch {
	case errors.Is(err, sidecar.ErrChanged), errors.Is(err, context.Canceled):
		return false, true
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		s.blockFolder(photo)
		return fail(err)
	case err != nil:
		return fail(err)
	}
	logger.Log.Debug("ratings: file agrees", "photo", photo, "stars", d, "replaced", f)
	if !written.Exists {
		return s.forget(old, known), false
	}
	// What we wrote: reading again could take another program's save for ours.
	return s.remember(old, known, remembered(photo, &written, d)), false
}

// saw records what a file said at a question and reports whether that is news.
func (s *Service) saw(photo string, file fileStars) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = make(map[string]fileStars)
	}
	earlier, ok := s.seen[photo]
	s.seen[photo] = file
	return !ok || earlier != file
}

// shownOf is what the file said in the question on screen.
func (s *Service) shownOf(photo string) fileStars {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown[photo]
}

// ShownQuestion records that the window has put the folder's question on screen.
// Reading the state is not that: another message can be in its place.
func (s *Service) ShownQuestion(dirPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		s.shown = make(map[string]fileStars)
	}
	dir := filepath.Clean(dirPath)
	for photo, file := range s.offered {
		if photofiles.IsWithin(photo, dir) {
			s.shown[photo] = file
		}
	}
}

func remembered(photo string, file *sidecar.File, stars int) storage.RatingSidecar {
	row := storage.RatingSidecar{PhotoPath: photo, SidecarPath: file.Path, Rating: stars, Size: file.Size}
	if file.Exists && time.Since(file.ModTime) >= untrustedAge {
		row.Modified = file.ModTime.UnixNano()
	}
	return row
}

func (s *Service) remember(old storage.RatingSidecar, known bool, row storage.RatingSidecar) bool {
	if row.Problem != storage.SidecarConflict {
		s.closeQuestion(row.PhotoPath)
	}
	if known && row == old {
		return false
	}
	if err := s.store.SaveRatingSidecar(row); err != nil {
		logger.Log.Error("ratings: cannot save to the database", "error", err)
		return false
	}
	return !known || row.Problem != old.Problem
}

// closeQuestion drops what was on screen: the same stars in a later conflict
// have not been seen.
func (s *Service) closeQuestion(photo string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.offered, photo)
	delete(s.shown, photo)
}

func (s *Service) forget(old storage.RatingSidecar, known bool) bool {
	s.closeQuestion(old.PhotoPath)
	if !known {
		return false
	}
	if err := s.store.DeleteRatingSidecar(old.PhotoPath); err != nil {
		logger.Log.Error("ratings: cannot save to the database", "error", err)
		return false
	}
	return true
}

func (s *Service) folderBlocked(photo string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blocked[filepath.Dir(photo)]
}

func (s *Service) blockFolder(photo string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocked == nil {
		s.blocked = make(map[string]bool)
	}
	s.blocked[filepath.Dir(photo)] = true
}

func (s *Service) emitChanged(photos []string) {
	if len(photos) == 0 {
		return
	}
	s.mu.Lock()
	open := s.folder
	s.mu.Unlock()
	folders := make(map[string]bool)
	for _, photo := range photos {
		dir := filepath.Dir(photo)
		if open != "" && photofiles.IsWithin(photo, open) {
			dir = open
		}
		folders[dir] = true
	}
	for dir := range folders {
		s.host.Emit("ratings-changed", dir)
	}
}

// RatingFiles says how the .xmp files of a folder's photos stand.
type RatingFiles struct {
	Saved    int               `json:"saved"`
	Waiting  int               `json:"waiting"`
	Failed   int               `json:"failed"`
	ToDecide int               `json:"toDecide"`
	Unsaved  int               `json:"unsaved"`
	Photos   map[string]string `json:"photos"`
	Announce bool              `json:"announce"` // the person has not yet been told that files are written
}

// State returns the state of the rating files below a folder.
func (s *Service) State(dirPath string) (*RatingFiles, error) {
	result := &RatingFiles{Photos: map[string]string{}}
	if !s.settings().Enabled {
		return result, nil
	}
	announced, err := s.store.GetConfig(AnnouncedKey)
	if err != nil {
		logger.Log.Warn("ratings: cannot read the database", "error", err)
	}
	result.Announce = announced == ""
	dir := filepath.Clean(dirPath)
	rows, err := s.store.GetRatingSidecarsInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the state of the rating files: %w", err)
	}
	for _, row := range rows {
		state := row.Problem
		if state == "" {
			state = "saved"
		} else if _, err := os.Lstat(row.PhotoPath); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		result.Photos[row.PhotoPath] = state
	}
	s.mu.Lock()
	for photo, state := range result.Photos {
		if seen, ok := s.seen[photo]; ok && state == storage.SidecarConflict {
			if s.offered == nil {
				s.offered = make(map[string]fileStars)
			}
			s.offered[photo] = seen
		}
	}
	for photo := range s.waiting {
		if photofiles.IsWithin(photo, dir) {
			result.Photos[photo] = "waiting"
		}
	}
	s.mu.Unlock()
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

// FileState is one photo's state, in the words of RatingFiles.Photos.
func (s *Service) FileState(path string) string {
	if !s.settings().Enabled {
		return ""
	}
	s.mu.Lock()
	_, waiting := s.waiting[path]
	s.mu.Unlock()
	if waiting {
		return "waiting"
	}
	row, known, err := s.store.GetRatingSidecar(path)
	if err != nil {
		logger.Log.Warn("ratings: could not load the state of a rating file", "path", path, "error", err)
		return ""
	}
	switch {
	case !known:
		return ""
	case row.Problem != "":
		return row.Problem
	}
	return "saved"
}

// Announced records that the person has been told about the files.
func (s *Service) Announced() error {
	if err := s.store.SetConfig(AnnouncedKey, "true"); err != nil {
		return fmt.Errorf("failed to save that the notice was seen: %w", err)
	}
	return nil
}

// Resolve settles every photo below a folder whose stars differ from its file,
// with the stars of the files or with those of CullSnap.
func (s *Service) Resolve(ctx context.Context, dirPath string, useFiles bool) error {
	how := syncSave
	if useFiles {
		how = syncUseFile
	}
	return s.settle(ctx, dirPath, storage.SidecarConflict, how)
}

// SaveOlder writes the files for the ratings of a folder that were given before
// CullSnap saved them in files.
func (s *Service) SaveOlder(ctx context.Context, dirPath string) error {
	return s.settle(ctx, dirPath, storage.SidecarUnsaved, syncSave)
}

func (s *Service) settle(ctx context.Context, dirPath, problem string, how ratingSync) error {
	rows, err := s.store.GetRatingSidecarsInDirectory(filepath.Clean(dirPath))
	if err != nil {
		return fmt.Errorf("failed to find the photos to settle: %w", err)
	}
	// Read before any wait.
	answered := make(map[string]fileStars, len(rows))
	for _, row := range rows {
		answered[row.PhotoPath] = s.shownOf(row.PhotoPath)
	}
	if err := s.locks.Files.LockContext(ctx); err != nil {
		return fmt.Errorf("failed to wait for the files: %w", err)
	}
	defer s.locks.Files.Unlock()
	s.WriteWaiting(ctx)
	folders := &folderCache{}
	var changed []string
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		now, known, err := s.store.GetRatingSidecar(row.PhotoPath)
		if err != nil || !known || now.Problem != problem {
			continue
		}
		s.syncBounded(ctx, folders, row.PhotoPath, how, answered[row.PhotoPath])
		// Also if asked again: the window has to read the new question before an answer
		// can cover it.
		changed = append(changed, row.PhotoPath)
	}
	s.emitChanged(changed)
	return nil
}
