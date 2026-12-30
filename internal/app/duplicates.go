package app

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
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
	Missing   []string `json:"missing"` // no longer in the duplicates folder
	Errors    []string `json:"errors"`  // still in the duplicates folder; undo can be retried
	Cancelled bool     `json:"cancelled"`
}

// duplicateJournal records one batch of moves in the database.
type duplicateJournal struct {
	store   *storage.SQLiteStore
	batchID int64
	dir     string
}

// RecordMove implements dedupe.MoveJournal.
func (j *duplicateJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	return j.store.RecordDuplicateMove(j.batchID, j.dir, originalPath, movedPath, size)
}

// ForgetMove implements dedupe.MoveJournal.
func (j *duplicateJournal) ForgetMove(id int64) error {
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
	wailsRuntime.EventsEmit(a.ctx, "dedupe-progress", map[string]interface{}{
		"current": current,
		"total":   total,
		"message": message,
	})
}

func (a *App) setDuplicatePlan(plan duplicatePlan) {
	a.dedupeMutex.Lock()
	defer a.dedupeMutex.Unlock()
	a.dedupePlan = plan
}

// MoveDuplicates moves photos that the user confirmed into "duplicates" folders.
// Every path must come from the last FindDuplicates result for dirPath.
func (a *App) MoveDuplicates(dirPath string, paths []string) (*MoveDuplicatesResult, error) {
	ctx, finish, err := a.startDedupeRun(a.ctx)
	if err != nil {
		return nil, err
	}
	defer finish()
	return a.moveDuplicates(ctx, dirPath, paths, a.emitDedupeProgress)
}

func (a *App) moveDuplicates(ctx context.Context, dirPath string, paths []string, progress func(current, total int, message string)) (*MoveDuplicatesResult, error) {
	dir := filepath.Clean(dirPath)

	a.dedupeMutex.Lock()
	plan := a.dedupePlan
	a.dedupePlan = duplicatePlan{} // each scan can be confirmed once
	a.dedupeMutex.Unlock()

	if plan.dir != dir {
		return nil, errors.New("the duplicate scan is out of date, run Find Duplicates again")
	}
	shots, err := plan.selectShots(paths)
	if err != nil {
		return nil, err
	}

	logger.Log.Info("dedup: moving confirmed duplicates", "path", dir, "photos", len(shots), "files", len(paths))
	journal := &duplicateJournal{store: a.store, batchID: time.Now().UnixNano(), dir: dir}
	moves, errs := dedupe.MoveDuplicates(ctx, shots, journal, progress)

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
func (a *App) UndoDuplicateMove(dirPath string) (*UndoDuplicatesResult, error) {
	ctx, finish, err := a.startDedupeRun(a.ctx)
	if err != nil {
		return nil, err
	}
	defer finish()
	return a.undoDuplicateMove(ctx, dirPath, a.emitDedupeProgress)
}

func (a *App) undoDuplicateMove(ctx context.Context, dirPath string, progress func(current, total int, message string)) (*UndoDuplicatesResult, error) {
	moves, err := a.store.GetLastDuplicateMoves(filepath.Clean(dirPath))
	if err != nil {
		return nil, err
	}
	logger.Log.Info("dedup: undoing last move", "path", dirPath, "count", len(moves))

	res := &UndoDuplicatesResult{Renamed: []string{}, Missing: []string{}, Errors: []string{}}
	shots := groupMovesByShot(moves)
	for i, shot := range shots {
		if ctx.Err() != nil {
			res.Cancelled = true
			break
		}
		if undoErr := a.undoShot(shot, res); undoErr != nil {
			logger.Log.Error("dedup: undo failed", "path", shot[0].MovedPath, "error", undoErr)
			res.Errors = append(res.Errors, undoErr.Error())
		}
		progress(i+1, len(shots), "Restoring photos...")
	}
	return res, nil
}

// groupMovesByShot puts the files of one photo together, so that a RAW and its
// JPEG are restored as a pair. Files are matched the same way as in the scan.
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
func (a *App) undoShot(shot []storage.DuplicateMove, res *UndoDuplicatesResult) error {
	var files []dedupe.Move
	ids := make(map[string]int64) // by moved path
	for _, m := range shot {
		restorable, err := a.checkRestorable(m, res)
		if err != nil {
			return err
		}
		if restorable {
			files = append(files, dedupe.Move{OriginalPath: m.OriginalPath, MovedPath: m.MovedPath})
			ids[m.MovedPath] = m.ID
		}
	}
	if len(files) == 0 {
		return nil
	}

	wanted := make(map[string]string, len(files))
	for _, file := range files {
		wanted[file.MovedPath] = file.OriginalPath
	}
	restored, err := dedupe.RestoreDuplicate(files)
	if err != nil {
		err = fmt.Errorf("failed to restore %s: %w", files[0].OriginalPath, err)
	}
	for _, file := range restored {
		res.Restored++
		if file.OriginalPath != wanted[file.MovedPath] {
			res.Renamed = append(res.Renamed, file.OriginalPath)
		}
		err = errors.Join(err, a.store.DeleteDuplicateMove(ids[file.MovedPath]))
	}
	return err
}

// checkRestorable reports whether a moved file is there to be restored. It drops
// records that no longer describe a moved file.
func (a *App) checkRestorable(m storage.DuplicateMove, res *UndoDuplicatesResult) (bool, error) {
	// If the original folder is unreachable, the drive is probably unplugged.
	// Treating the photos as missing would then throw away the undo record.
	if _, err := os.Stat(filepath.Dir(m.OriginalPath)); err != nil {
		return false, fmt.Errorf("failed to reach the original folder: %w", err)
	}

	moved, err := os.Lstat(m.MovedPath)
	switch {
	case errors.Is(err, os.ErrNotExist) && isIntact(m):
		// An earlier undo restored this file but stopped before dropping its record.
		res.Restored++
		return false, a.store.DeleteDuplicateMove(m.ID)
	case errors.Is(err, os.ErrNotExist):
		res.Missing = append(res.Missing, m.MovedPath)
		return false, a.store.DeleteDuplicateMove(m.ID)
	case err != nil:
		return false, fmt.Errorf("failed to inspect moved photo: %w", err)
	}

	// The app can crash after recording a move but before finishing it. The
	// original is then still in place, and the other file only holds the name.
	unfinished, err := dedupe.DiscardUnfinished(m.MovedPath, m.OriginalPath)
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

// isIntact reports whether the photo is at its original place with its full size.
func isIntact(m storage.DuplicateMove) bool {
	info, err := os.Lstat(m.OriginalPath)
	return err == nil && info.Size() == m.Size
}
