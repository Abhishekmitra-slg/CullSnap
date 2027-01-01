package moves

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/filemove"
	"cullsnap/internal/logger"
	"cullsnap/internal/ratings"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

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

type moveJournal struct {
	store   Store
	kind    storage.MoveKind
	batchID int64
	dir     string
}

// RecordMove implements filemove.Journal.
func (j *moveJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	by, err := j.store.Person()
	if err != nil {
		return 0, err
	}
	return j.store.RecordMove(by, j.kind, j.batchID, j.dir, originalPath, movedPath, size)
}

func (j *moveJournal) ForgetMove(id int64) error {
	by, err := j.store.Person()
	if err != nil {
		return err
	}
	return j.store.EndMove(by, id, storage.NotMoved, "")
}

// MoveDuplicates moves confirmed photos into "duplicates" folders. Every path
// must be in a GetSimilarGroups group of dirPath and of a photo not meant to stay.
func (s *Service) MoveDuplicates(appCtx context.Context, dirPath string, paths []string) (_ *MoveDuplicatesResult, err error) {
	ctx, finish, err := s.locks.StartRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := s.listedJob(ctx, JobDuplicateMove, dirPath, "dedupe-progress")
	defer job.Finish(ctx, &err)
	// The ratings go into their files first, and none is written during the move.
	if err := s.locks.Files.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer s.locks.Files.Unlock()
	s.ratings.WriteWaiting(ctx)
	if s.ratings.DriveStalled(dirPath) {
		return nil, ratings.ErrDriveNotAnswering
	}
	res, err := s.moveDuplicates(ctx, dirPath, paths, progress)
	if res != nil && len(res.Errors) > 0 {
		job.ReportFailures(ctx, len(res.Moved), "Some photos could not be moved. Details are in the log.")
	}
	return res, err
}

func (s *Service) moveDuplicates(ctx context.Context, dirPath string, paths []string, progress func(current, total int, message string)) (*MoveDuplicatesResult, error) {
	dir := filepath.Clean(dirPath)

	shots, err := s.selectSimilar(ctx, dir, paths)
	if err != nil {
		return nil, err
	}
	// Looked up just now, so there can be more files than were asked for, such as a
	// rating file written just before.
	var files []string
	for _, shot := range shots {
		files = append(files, shot...)
	}

	logger.Log.Info("dedup: moving confirmed duplicates", "path", dir, "photos", len(shots), "files", len(files))
	sweepTemporaryCopies(files, dedupe.DuplicatesDirName)
	journal := &moveJournal{store: s.store, kind: storage.MoveDuplicate, batchID: time.Now().UnixNano(), dir: dir}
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

// UndoDuplicateMove puts back the latest moved batch of dirPath. It works after
// a restart because moves are recorded in the database.
func (s *Service) UndoDuplicateMove(appCtx context.Context, dirPath string) (_ *UndoDuplicatesResult, err error) {
	ctx, finish, err := s.locks.StartRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := s.listedJob(ctx, JobDuplicateUndo, dirPath, "dedupe-progress")
	defer job.Finish(ctx, &err)
	// The ratings go into their files first, and none is written during the move.
	if err := s.locks.Files.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer s.locks.Files.Unlock()
	s.ratings.WriteWaiting(ctx)
	if s.ratings.DriveStalled(dirPath) {
		return nil, ratings.ErrDriveNotAnswering
	}
	res, err := s.undoDuplicateMove(ctx, dirPath, progress)
	if res != nil && len(res.Errors) > 0 {
		job.ReportFailures(ctx, res.Restored, "Some photos could not be restored. Details are in the log.")
	}
	return res, err
}

func (s *Service) undoDuplicateMove(ctx context.Context, dirPath string, progress func(current, total int, message string)) (*UndoDuplicatesResult, error) {
	return s.undoMoves(ctx, storage.MoveDuplicate, dirPath, progress)
}

func folderOf(kind storage.MoveKind) string {
	if kind == storage.MoveReject {
		return filemove.RejectsFolder
	}
	return filemove.DuplicatesFolder
}

func (s *Service) undoMoves(ctx context.Context, kind storage.MoveKind, dirPath string, progress func(current, total int, message string)) (*UndoDuplicatesResult, error) {
	moves, err := s.store.GetLastMoves(kind, filepath.Clean(dirPath))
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
		if undoErr := s.undoShot(shot, folder, filepath.Clean(dirPath), res); undoErr != nil {
			logger.Log.Error("dedup: undo failed", "path", shot[0].MovedPath, "error", undoErr)
			res.Errors = append(res.Errors, undoErr.Error())
		}
		progress(i+1, len(shots), "Restoring photos...")
	}
	return res, nil
}

// groupMovesByShot groups one photo's files, matched as in the scan, so that they
// are restored together.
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

// undoShot restores one photo's files and drops their records. If the restore
// fails, the records stay for a retry.
func (s *Service) undoShot(shot []storage.DuplicateMove, folder, sessionID string, res *UndoDuplicatesResult) error {
	var files []storage.DuplicateMove
	for _, m := range shot {
		restorable, err := s.checkRestorable(m, folder, sessionID, res)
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

	// An interrupted undo may have restored part of the photo. The rest must follow
	// under the names chosen then, or they would not match. A missing name means it
	// stopped before moving anything.
	resume := true
	for _, m := range files {
		resume = resume && m.RestorePath != ""
	}
	requests := make([]filemove.Move, 0, len(files))
	wanted := make(map[string]string, len(files))
	batchOf := make(map[string]int64, len(files))
	journal := &restoreJournal{store: s.store, ids: make(map[string]int64, len(files))}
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
			err = errors.Join(err, s.movePhotoData(original, file.OriginalPath, batchOf[file.MovedPath]))
		}
		err = errors.Join(err, s.store.CarryMarks(file.MovedPath, file.OriginalPath, sessionID, time.Unix(0, batchOf[file.MovedPath])))
		err = errors.Join(err, s.endMove(journal.ids[file.MovedPath], storage.MovedBack, file.OriginalPath))
	}
	return err
}

// checkRestorable reports whether a moved file can be restored. It drops records
// that no longer describe one.
func (s *Service) checkRestorable(m storage.DuplicateMove, folder, sessionID string, res *UndoDuplicatesResult) (bool, error) {
	// An unreachable original folder is probably an unplugged drive: treating the
	// photos as missing would throw away the undo record.
	if _, err := os.Stat(filepath.Dir(m.OriginalPath)); err != nil {
		return false, fmt.Errorf("failed to reach the original folder: %w", err)
	}

	if m.RestorePath != "" {
		// A crash may have come while a restored file was moved back because another
		// failed. Its place then only holds the name.
		if _, err := filemove.DiscardUnfinished(m.MovedPath, m.RestorePath, folder); err != nil {
			return false, err
		}
	}

	moved, err := os.Lstat(m.MovedPath)
	switch {
	case errors.Is(err, os.ErrNotExist) && wasRestored(m):
		res.Restored++
		if m.RestorePath != m.OriginalPath {
			res.Renamed = append(res.Renamed, m.RestorePath)
			if err := s.movePhotoData(m.OriginalPath, m.RestorePath, m.BatchID); err != nil {
				return false, err
			}
		}
		if err := s.store.CarryMarks(m.MovedPath, m.RestorePath, sessionID, time.Unix(0, m.BatchID)); err != nil {
			return false, err
		}
		return false, s.endMove(m.ID, storage.MovedBack, m.RestorePath)
	case errors.Is(err, os.ErrNotExist) && isIntact(m):
		res.Restored++
		if err := s.store.CarryMarks(m.MovedPath, m.OriginalPath, sessionID, time.Unix(0, m.BatchID)); err != nil {
			return false, err
		}
		return false, s.endMove(m.ID, storage.MovedBack, "")
	case errors.Is(err, os.ErrNotExist):
		res.Missing = append(res.Missing, m.MovedPath)
		// Or a later file under the old name would be taken for a rejected one.
		if err := s.clearMarks(m.OriginalPath, m.BatchID); err != nil {
			return false, err
		}
		return false, s.endMove(m.ID, storage.MovedAndGone, "")
	case err != nil:
		return false, fmt.Errorf("failed to inspect moved photo: %w", err)
	}

	// A crash after recording a move leaves the original in place and the other
	// file only holding the name.
	unfinished, err := filemove.DiscardUnfinished(m.MovedPath, m.OriginalPath, folder)
	if err != nil {
		return false, err
	}
	if unfinished {
		return false, s.endMove(m.ID, storage.NotMoved, "")
	}
	if isIntact(m) && moved.Size() != m.Size {
		logger.Log.Warn("dedup: move never finished, original is intact", "original", m.OriginalPath, "partial", m.MovedPath)
		return false, s.endMove(m.ID, storage.NotMoved, "")
	}
	return true, nil
}

// movePhotoData lets a photo's marks follow it to its restored name. If another
// file has the old name, marks made since the move are that file's.
func (s *Service) movePhotoData(oldPath, newPath string, batchID int64) error {
	var markedBefore time.Time
	if _, err := os.Lstat(oldPath); err == nil {
		markedBefore = time.Unix(0, batchID)
	}
	return s.store.MovePhotoData(oldPath, newPath, markedBefore)
}

// wasRestored reports whether an earlier undo already put the photo in place.
func wasRestored(m storage.DuplicateMove) bool {
	if m.RestorePath == "" {
		return false
	}
	info, err := os.Lstat(m.RestorePath)
	return err == nil && info.Size() == m.Size && !filemove.IsReservation(m.RestorePath, m.MovedPath)
}

// Taken keeps a restore from a numbered name under which another photo's marks
// are stored, which would be lost.
func (j *restoreJournal) Taken(path string) (bool, error) {
	return j.store.HasMarks(path)
}

type restoreJournal struct {
	store Store
	ids   map[string]int64
}

func (j *restoreJournal) RecordMove(originalPath, movedPath string, _ int64) (int64, error) {
	id, ok := j.ids[originalPath]
	if !ok {
		return 0, fmt.Errorf("failed to find the move record of %s", originalPath)
	}
	return id, j.store.SetDuplicateRestorePath(id, movedPath)
}

// ForgetMove implements filemove.Journal. The record stays, because the photo is
// still in the folder it was moved to.
func (j *restoreJournal) ForgetMove(id int64) error {
	return j.store.SetDuplicateRestorePath(id, "")
}

// sweepTemporaryCopies removes copies a crash left. They are harmless, so a
// failure does not stop the caller.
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

func isIntact(m storage.DuplicateMove) bool {
	info, err := os.Lstat(m.OriginalPath)
	return err == nil && info.Size() == m.Size
}
