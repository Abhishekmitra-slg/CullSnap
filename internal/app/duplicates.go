package app

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/filemove"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// duplicatePlan is the set of moves proposed by the last scan. MoveDuplicates
// accepts only these paths, because Wails exposes it to the whole frontend and it
// must not be usable to move arbitrary files.
type duplicatePlan struct {
	dir    string
	shots  [][]string     // the files of each photo, which only move together
	shotOf map[string]int // file path to index in shots
}

// selectShots returns the photos that the given files belong to. It fails for a
// file that was not proposed, and for a photo that is only partly included.
func (p *duplicatePlan) selectShots(paths []string) ([][]string, error) {
	requested := make(map[string]bool, len(paths))
	for _, path := range paths {
		if _, ok := p.shotOf[path]; !ok {
			return nil, fmt.Errorf("failed to move %s: it was not found by the last duplicate scan", path)
		}
		requested[path] = true
	}
	var selected [][]string
	seen := make(map[int]bool)
	for _, path := range paths {
		index := p.shotOf[path]
		if seen[index] {
			continue
		}
		seen[index] = true
		for _, file := range p.shots[index] {
			if !requested[file] {
				return nil, fmt.Errorf("failed to move %s: it belongs together with %s", path, file)
			}
		}
		selected = append(selected, p.shots[index])
	}
	return selected, nil
}

// MovedDuplicate tells the frontend where a duplicate went.
type MovedDuplicate struct {
	OriginalPath string `json:"originalPath"`
	MovedPath    string `json:"movedPath"`
}

// MoveDuplicatesResult reports what a move did, including a partial one.
type MoveDuplicatesResult struct {
	Moved     []MovedDuplicate `json:"moved"`
	Errors    []string         `json:"errors"`
	Cancelled bool             `json:"cancelled"`
}

// UndoDuplicatesResult reports what an undo did.
type UndoDuplicatesResult struct {
	Restored  int      `json:"restored"`
	Renamed   []string `json:"renamed"` // restored under a new name because the old one was taken
	Missing   []string `json:"missing"` // no longer in the folder they were moved to
	Errors    []string `json:"errors"`  // still in that folder; undo can be retried
	Cancelled bool     `json:"cancelled"`
}

// moveJournal records one batch of moves in the database.
type moveJournal struct {
	store   *storage.SQLiteStore
	kind    storage.MoveKind
	batchID int64
	dir     string
}

// RecordMove implements filemove.Journal.
func (j *moveJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	return j.store.RecordMove(j.kind, j.batchID, j.dir, originalPath, movedPath, size)
}

// ForgetMove implements filemove.Journal.
func (j *moveJournal) ForgetMove(id int64) error {
	return j.store.DeleteDuplicateMove(id)
}

// startDedupeRun makes scans, moves and undos exclusive, since they work on the
// same files, and registers the run so that CancelDeduplicate can stop it.
func (a *App) startDedupeRun(parent context.Context) (context.Context, func(), error) {
	if !a.dedupeRunMu.TryLock() {
		return nil, nil, errors.New("another duplicate operation is still running")
	}
	ctx, cancel := context.WithCancel(parent)
	a.dedupeMutex.Lock()
	a.dedupeCancel = cancel
	a.dedupeMutex.Unlock()

	return ctx, func() {
		a.dedupeMutex.Lock()
		a.dedupeCancel = nil
		a.dedupeMutex.Unlock()
		cancel()
		a.dedupeRunMu.Unlock()
	}, nil
}

func (a *App) emitDedupeProgress(current, total int, message string) {
	a.emit("dedupe-progress", map[string]interface{}{
		"current": current,
		"total":   total,
		"message": message,
	})
}

// startDedupeJob lists a scan, move or undo as a job. Stopping the job cancels the
// returned context, and progress reports to the job as well as to the window. The
// context lives until the run ends, which cancels its parent.
func (a *App) startDedupeJob(parent context.Context, kind, dir string) (context.Context, func(current, total int, message string), *jobs.Handle) {
	ctx, cancel := context.WithCancel(parent)
	job := a.jobs.Start(kind, filepath.Clean(dir), unitPhotos, cancel)
	return ctx, func(current, total int, message string) {
		job.Progress(int64(current), int64(total), message)
		a.emitDedupeProgress(current, total, message)
	}, job
}

func (a *App) setDuplicatePlan(plan duplicatePlan) {
	a.dedupeMutex.Lock()
	defer a.dedupeMutex.Unlock()
	a.dedupePlan = plan
}

// MoveDuplicates moves photos that the user confirmed into "duplicates" folders.
// Every path must come from the last FindDuplicates result for dirPath.
func (a *App) MoveDuplicates(dirPath string, paths []string) (_ *MoveDuplicatesResult, err error) {
	appCtx, end, err := a.begin("duplicate move")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, finish, err := a.startDedupeRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := a.startDedupeJob(ctx, jobDuplicateMove, dirPath)
	defer job.Finish(ctx, &err)
	// The ratings go into their files first, and none is written during the move.
	if err := a.photoFiles.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer a.photoFiles.Unlock()
	a.writeWaitingRatings(ctx)
	if a.ratingDriveStalled(dirPath) {
		return nil, errDriveNotAnswering
	}
	res, err := a.moveDuplicates(ctx, dirPath, paths, progress)
	if res != nil && len(res.Errors) > 0 {
		reportFailures(ctx, job, len(res.Moved), "Some photos could not be moved. Details are in the log.")
	}
	return res, err
}

func (a *App) moveDuplicates(ctx context.Context, dirPath string, paths []string, progress func(current, total int, message string)) (*MoveDuplicatesResult, error) {
	dir := filepath.Clean(dirPath)

	a.dedupeMutex.Lock()
	plan := a.dedupePlan
	a.dedupePlan = duplicatePlan{} // each scan can be confirmed once
	a.dedupeMutex.Unlock()

	if plan.dir != dir {
		return nil, errors.New("the duplicate scan is out of date, search for similar shots again")
	}
	shots, err := plan.selectShots(paths)
	if err != nil {
		return nil, err
	}

	logger.Log.Info("dedup: moving confirmed duplicates", "path", dir, "photos", len(shots), "files", len(paths))
	sweepTemporaryCopies(paths, dedupe.DuplicatesDirName)
	journal := &moveJournal{store: a.store, kind: storage.MoveDuplicate, batchID: time.Now().UnixNano(), dir: dir}
	moves, errs := filemove.All(ctx, shots, dedupe.DuplicatesDirName, journal, func(current, total int) {
		progress(current, total, "Moving duplicate files...")
	})

	res := &MoveDuplicatesResult{Moved: make([]MovedDuplicate, 0, len(moves)), Errors: []string{}}
	for _, m := range moves {
		res.Moved = append(res.Moved, MovedDuplicate{OriginalPath: m.OriginalPath, MovedPath: m.MovedPath})
	}
	for _, moveErr := range errs {
		if errors.Is(moveErr, context.Canceled) {
			res.Cancelled = true
			continue
		}
		logger.Log.Error("dedup: move failed", "error", moveErr)
		res.Errors = append(res.Errors, moveErr.Error())
	}
	return res, nil
}

// UndoDuplicateMove puts the most recently moved batch for dirPath back where it
// came from. It works after a restart because moves are recorded in the database.
func (a *App) UndoDuplicateMove(dirPath string) (_ *UndoDuplicatesResult, err error) {
	appCtx, end, err := a.begin("undo of a duplicate move")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, finish, err := a.startDedupeRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := a.startDedupeJob(ctx, jobDuplicateUndo, dirPath)
	defer job.Finish(ctx, &err)
	// The ratings go into their files first, and none is written during the move.
	if err := a.photoFiles.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer a.photoFiles.Unlock()
	a.writeWaitingRatings(ctx)
	if a.ratingDriveStalled(dirPath) {
		return nil, errDriveNotAnswering
	}
	res, err := a.undoDuplicateMove(ctx, dirPath, progress)
	if res != nil && len(res.Errors) > 0 {
		reportFailures(ctx, job, res.Restored, "Some photos could not be restored. Details are in the log.")
	}
	return res, err
}

func (a *App) undoDuplicateMove(ctx context.Context, dirPath string, progress func(current, total int, message string)) (*UndoDuplicatesResult, error) {
	return a.undoMoves(ctx, storage.MoveDuplicate, dirPath, progress)
}

// folderOf returns the subfolder that moves of a kind go to.
func folderOf(kind storage.MoveKind) string {
	if kind == storage.MoveReject {
		return filemove.RejectsFolder
	}
	return filemove.DuplicatesFolder
}

// undoMoves puts the most recent batch of one kind for dirPath back.
func (a *App) undoMoves(ctx context.Context, kind storage.MoveKind, dirPath string, progress func(current, total int, message string)) (*UndoDuplicatesResult, error) {
	moves, err := a.store.GetLastMoves(kind, filepath.Clean(dirPath))
	if err != nil {
		return nil, err
	}
	folder := folderOf(kind)
	logger.Log.Info("dedup: undoing last move", "path", dirPath, "kind", kind, "count", len(moves))

	touched := make([]string, 0, 2*len(moves))
	for _, m := range moves {
		touched = append(touched, m.OriginalPath, m.MovedPath)
	}
	sweepTemporaryCopies(touched, folder)

	res := &UndoDuplicatesResult{Renamed: []string{}, Missing: []string{}, Errors: []string{}}
	shots := groupMovesByShot(moves)
	for i, shot := range shots {
		if ctx.Err() != nil {
			res.Cancelled = true
			break
		}
		if undoErr := a.undoShot(shot, folder, filepath.Clean(dirPath), res); undoErr != nil {
			logger.Log.Error("dedup: undo failed", "path", shot[0].MovedPath, "error", undoErr)
			res.Errors = append(res.Errors, undoErr.Error())
		}
		progress(i+1, len(shots), "Restoring photos...")
	}
	return res, nil
}

// groupMovesByShot puts the files of one photo together, so that a RAW, its
// JPEG and their edit files are restored together. Files are matched the same way as in the scan.
func groupMovesByShot(moves []storage.DuplicateMove) [][]storage.DuplicateMove {
	var shots [][]storage.DuplicateMove
	index := make(map[raw.ShotKey]int)
	for _, m := range moves {
		key := raw.ShotKeyOf(m.OriginalPath)
		i, ok := index[key]
		if !ok {
			i = len(shots)
			index[key] = i
			shots = append(shots, nil)
		}
		shots[i] = append(shots[i], m)
	}
	return shots
}

// undoShot restores the files of one photo and drops their records. When it returns
// an error from the restore itself, the records stay so that the user can retry.
func (a *App) undoShot(shot []storage.DuplicateMove, folder, sessionID string, res *UndoDuplicatesResult) error {
	var files []storage.DuplicateMove
	for _, m := range shot {
		restorable, err := a.checkRestorable(m, folder, sessionID, res)
		if err != nil {
			return err
		}
		if restorable {
			files = append(files, m)
		}
	}
	if len(files) == 0 {
		return nil
	}

	// An interrupted undo may have restored part of the photo already. The rest then
	// has to follow under the names chosen at that time, or they would not match. If
	// one name is missing, the undo stopped before it moved anything.
	resume := true
	for _, m := range files {
		resume = resume && m.RestorePath != ""
	}
	requests := make([]filemove.Move, 0, len(files))
	wanted := make(map[string]string, len(files)) // by moved path
	batchOf := make(map[string]int64, len(files)) // by moved path
	journal := &restoreJournal{store: a.store, ids: make(map[string]int64, len(files))}
	for _, m := range files {
		target := m.OriginalPath
		if resume {
			target = m.RestorePath
		} else if m.RestorePath != "" {
			if _, err := filemove.DiscardUnfinished(m.RestorePath, m.MovedPath, folder); err != nil {
				return err
			}
		}
		requests = append(requests, filemove.Move{OriginalPath: target, MovedPath: m.MovedPath})
		wanted[m.MovedPath] = m.OriginalPath
		batchOf[m.MovedPath] = m.BatchID
		journal.ids[m.MovedPath] = m.ID
	}
	logger.Log.Debug("dedup: restoring photo", "path", files[0].MovedPath, "files", len(files), "resume", resume)
	restored, err := filemove.Restore(requests, folder, journal)
	if err != nil {
		err = fmt.Errorf("failed to restore %s: %w", files[0].OriginalPath, err)
	}
	for _, file := range restored {
		res.Restored++
		if original := wanted[file.MovedPath]; file.OriginalPath != original {
			res.Renamed = append(res.Renamed, file.OriginalPath)
			err = errors.Join(err, a.movePhotoData(original, file.OriginalPath, batchOf[file.MovedPath]))
		}
		err = errors.Join(err, a.store.CarryMarks(file.MovedPath, file.OriginalPath, sessionID, time.Unix(0, batchOf[file.MovedPath])))
		err = errors.Join(err, a.store.DeleteDuplicateMove(journal.ids[file.MovedPath]))
	}
	return err
}

// checkRestorable reports whether a moved file is there to be restored. It drops
// records that no longer describe a moved file.
func (a *App) checkRestorable(m storage.DuplicateMove, folder, sessionID string, res *UndoDuplicatesResult) (bool, error) {
	// If the original folder is unreachable, the drive is probably unplugged.
	// Treating the photos as missing would then throw away the undo record.
	if _, err := os.Stat(filepath.Dir(m.OriginalPath)); err != nil {
		return false, fmt.Errorf("failed to reach the original folder: %w", err)
	}

	if m.RestorePath != "" {
		// The crash may have come while a restored file was moved back again because
		// another file of the photo failed. Its place then only holds the name.
		if _, err := filemove.DiscardUnfinished(m.MovedPath, m.RestorePath, folder); err != nil {
			return false, err
		}
	}

	moved, err := os.Lstat(m.MovedPath)
	switch {
	case errors.Is(err, os.ErrNotExist) && wasRestored(m):
		// An earlier undo restored this file but stopped before dropping its record.
		res.Restored++
		if m.RestorePath != m.OriginalPath {
			res.Renamed = append(res.Renamed, m.RestorePath)
			if err := a.movePhotoData(m.OriginalPath, m.RestorePath, m.BatchID); err != nil {
				return false, err
			}
		}
		if err := a.store.CarryMarks(m.MovedPath, m.RestorePath, sessionID, time.Unix(0, m.BatchID)); err != nil {
			return false, err
		}
		return false, a.store.DeleteDuplicateMove(m.ID)
	case errors.Is(err, os.ErrNotExist) && isIntact(m):
		// Somebody else already put the photo back.
		res.Restored++
		if err := a.store.CarryMarks(m.MovedPath, m.OriginalPath, sessionID, time.Unix(0, m.BatchID)); err != nil {
			return false, err
		}
		return false, a.store.DeleteDuplicateMove(m.ID)
	case errors.Is(err, os.ErrNotExist):
		res.Missing = append(res.Missing, m.MovedPath)
		// Or a later file under the old name would be taken for a rejected one.
		if err := a.store.ClearMarks(m.OriginalPath, m.BatchID); err != nil {
			return false, err
		}
		return false, a.store.DeleteDuplicateMove(m.ID)
	case err != nil:
		return false, fmt.Errorf("failed to inspect moved photo: %w", err)
	}

	// The app can crash after recording a move but before finishing it. The
	// original is then still in place, and the other file only holds the name.
	unfinished, err := filemove.DiscardUnfinished(m.MovedPath, m.OriginalPath, folder)
	if err != nil {
		return false, err
	}
	if unfinished {
		return false, a.store.DeleteDuplicateMove(m.ID)
	}
	if isIntact(m) && moved.Size() != m.Size {
		logger.Log.Warn("dedup: move never finished, original is intact", "original", m.OriginalPath, "partial", m.MovedPath)
		return false, a.store.DeleteDuplicateMove(m.ID)
	}
	return true, nil
}

// movePhotoData lets the marks of a photo follow it to the name it was restored
// under. If another file has the old name, what was marked since the move belongs
// to that file.
func (a *App) movePhotoData(oldPath, newPath string, batchID int64) error {
	var markedBefore time.Time
	if _, err := os.Lstat(oldPath); err == nil {
		markedBefore = time.Unix(0, batchID)
	}
	return a.store.MovePhotoData(oldPath, newPath, markedBefore)
}

// wasRestored reports whether an earlier undo already put the photo at the place it
// had chosen for it.
func wasRestored(m storage.DuplicateMove) bool {
	if m.RestorePath == "" {
		return false
	}
	info, err := os.Lstat(m.RestorePath)
	return err == nil && info.Size() == m.Size && !filemove.IsReservation(m.RestorePath, m.MovedPath)
}

// Taken keeps a restore from giving a photo a numbered name under which another
// photo's marks are stored, which would then be lost.
func (j *restoreJournal) Taken(path string) (bool, error) {
	return j.store.HasMarks(path)
}

// restoreJournal stores where an undo puts each file, before it moves.
type restoreJournal struct {
	store *storage.SQLiteStore
	ids   map[string]int64 // record IDs by the path in the duplicates folder
}

// RecordMove implements filemove.Journal.
func (j *restoreJournal) RecordMove(originalPath, movedPath string, _ int64) (int64, error) {
	id, ok := j.ids[originalPath]
	if !ok {
		return 0, fmt.Errorf("failed to find the move record of %s", originalPath)
	}
	return id, j.store.SetDuplicateRestorePath(id, movedPath)
}

// ForgetMove implements filemove.Journal. The record itself stays, because the
// photo is still in the folder it was moved to.
func (j *restoreJournal) ForgetMove(id int64) error {
	return j.store.SetDuplicateRestorePath(id, "")
}

// sweepTemporaryCopies removes unfinished copies that a crash left next to any of the
// given files. Leftovers are harmless, so a failure does not stop the caller.
func sweepTemporaryCopies(paths []string, folder string) {
	swept := make(map[string]bool)
	for _, path := range paths {
		dir := filepath.Dir(path)
		for _, dir := range []string{dir, filepath.Join(dir, folder)} {
			if swept[dir] {
				continue
			}
			swept[dir] = true
			if err := filemove.SweepTemporaryCopies(dir); err != nil {
				logger.Log.Debug("dedup: temporary copies not swept", "dir", dir, "error", err)
			}
		}
	}
}

// isIntact reports whether the photo is at its original place with its full size.
func isIntact(m storage.DuplicateMove) bool {
	info, err := os.Lstat(m.OriginalPath)
	return err == nil && info.Size() == m.Size
}
