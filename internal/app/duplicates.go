package app

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/logger"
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
	dir   string
	paths map[string]bool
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
	for _, path := range paths {
		if !plan.paths[path] {
			return nil, fmt.Errorf("failed to move %s: it was not found by the last duplicate scan", path)
		}
	}

	logger.Log.Info("dedup: moving confirmed duplicates", "path", dir, "count", len(paths))
	journal := &duplicateJournal{store: a.store, batchID: time.Now().UnixNano(), dir: dir}
	moves, errs := dedupe.MoveDuplicates(ctx, paths, journal, progress)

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
	for i, m := range moves {
		if ctx.Err() != nil {
			res.Cancelled = true
			break
		}
		if undoErr := a.undoOneMove(m, res); undoErr != nil {
			logger.Log.Error("dedup: undo failed", "path", m.MovedPath, "error", undoErr)
			res.Errors = append(res.Errors, undoErr.Error())
		}
		progress(i+1, len(moves), "Restoring photos...")
	}
	return res, nil
}

// undoOneMove restores one file and drops its record. When it returns an error
// from the restore itself, the record stays so that the user can retry.
func (a *App) undoOneMove(m storage.DuplicateMove, res *UndoDuplicatesResult) error {
	// If the original folder is unreachable, the drive is probably unplugged.
	// Treating the photos as missing would then throw away the undo record.
	if _, err := os.Stat(filepath.Dir(m.OriginalPath)); err != nil {
		return fmt.Errorf("failed to reach the original folder: %w", err)
	}

	moved, err := os.Lstat(m.MovedPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		res.Missing = append(res.Missing, m.MovedPath)
		return a.store.DeleteDuplicateMove(m.ID)
	case err != nil:
		return fmt.Errorf("failed to inspect moved photo: %w", err)
	}

	// The app can crash after recording a move but before finishing it. The
	// original is then still in place, and the other file is an incomplete copy.
	if original, statErr := os.Lstat(m.OriginalPath); statErr == nil && original.Size() == m.Size && moved.Size() != m.Size {
		logger.Log.Warn("dedup: move never finished, original is intact", "original", m.OriginalPath, "partial", m.MovedPath)
		return a.store.DeleteDuplicateMove(m.ID)
	}

	restoredPath, err := dedupe.RestoreDuplicate(m.MovedPath, m.OriginalPath)
	if err != nil {
		return fmt.Errorf("failed to restore %s: %w", m.OriginalPath, err)
	}
	res.Restored++
	if restoredPath != m.OriginalPath {
		res.Renamed = append(res.Renamed, restoredPath)
	}
	return a.store.DeleteDuplicateMove(m.ID)
}
