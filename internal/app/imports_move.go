package app

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"cullsnap/internal/ratings"
	"cullsnap/internal/storage"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Earlier versions kept imported photos in the cache. internal/imports moves them
// to the imports folder; this file runs it and tells the window.

const (
	importsMoveNoticeKey = "importsMoveNotice"
	progressInterval     = 100 * time.Millisecond
)

const errMovingImports = userError("Your imported photos are being moved. Try again when that has finished.")

type importsMoveState struct {
	copying atomic.Bool

	mu       sync.Mutex // guards the fields below and the stored notice
	cancel   context.CancelFunc
	problems []string
}

// ImportsFolderMove is a folder that has a new place.
type ImportsFolderMove struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ImportsMoveStatus describes the move of the photos of earlier versions.
type ImportsMoveStatus struct {
	Moved         []ImportsFolderMove `json:"moved"` // not yet acknowledged by the user
	PendingPhotos int                 `json:"pendingPhotos"`
	PendingBytes  int64               `json:"pendingBytes"`
	TargetDir     string              `json:"targetDir"`
	SyncProvider  string              `json:"syncProvider"` // "" if the target is not synced
	Problems      []string            `json:"problems"`
	Running       bool                `json:"running"`
}

// noticeJournal remembers each committed move, to tell the user once.
type noticeJournal struct {
	*storage.SQLiteStore
	a *App
}

// Commit implements imports.Journal.
func (j noticeJournal) Commit(id int64) error {
	moves, err := j.Pending()
	if err != nil {
		return err
	}
	if err := j.SQLiteStore.Commit(id); err != nil {
		return err
	}
	for _, m := range moves {
		if m.ID == id {
			j.a.addImportsMoveNotice(ImportsFolderMove{From: m.SourceDir, To: m.TargetDir})
		}
	}
	return nil
}

func (a *App) importsMoveNotice() []ImportsFolderMove {
	moves := []ImportsFolderMove{}
	value, err := a.store.GetConfig(importsMoveNoticeKey)
	if err == nil && value != "" {
		err = json.Unmarshal([]byte(value), &moves)
	}
	if err != nil {
		logger.Log.Warn("imports: cannot read the move notice", "error", err)
	}
	return moves
}

func (a *App) addImportsMoveNotice(move ImportsFolderMove) {
	a.importsMove.mu.Lock()
	defer a.importsMove.mu.Unlock()
	value, err := json.Marshal(append(a.importsMoveNotice(), move))
	if err == nil {
		err = a.store.SetConfig(importsMoveNoticeKey, string(value))
	}
	if err != nil {
		logger.Log.Warn("imports: cannot save the move notice", "error", err)
	}
}

// DismissImportsMoveNotice forgets the folders that the user was told about.
func (a *App) DismissImportsMoveNotice() (err error) {
	_, end, err := a.begin("dismissing the move notice")
	if err != nil {
		return err
	}
	defer end(&err)

	a.importsMove.mu.Lock()
	defer a.importsMove.mu.Unlock()
	if err := a.store.SetConfig(importsMoveNoticeKey, ""); err != nil {
		return fmt.Errorf("dismiss the notice: %w", err)
	}
	return nil
}

// importsMover returns nil before the config is loaded, and for an App that main
// did not set up, so that tests never touch real folders.
func (a *App) importsMover() (*imports.Mover, error) {
	if a.Paths == (paths.Layout{}) {
		return nil, nil
	}
	if a.settings.current.Load() == nil {
		return nil, nil
	}
	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	sources, err := a.earlierImportsDirs()
	if err != nil {
		return nil, err
	}
	// The settings can come from a copy of a real database, and then name real
	// folders, and so can its unfinished moves. A redirected app must not touch those.
	if dataDir := os.Getenv(paths.DataDirEnv); dataDir != "" {
		target, _, err := a.importsDir()
		if err != nil {
			return nil, err
		}
		outside := func(dir string) bool {
			inside, err := imports.Contains(dataDir, dir)
			return err != nil || !inside
		}
		if sources = slices.DeleteFunc(sources, outside); len(sources) == 0 || outside(target) {
			logger.Log.Info("imports: not moving folders outside the data folder", "dataDir", dataDir, "target", target)
			return nil, nil
		}
		begun, err := a.store.Pending()
		if err != nil {
			return nil, fmt.Errorf("read the unfinished moves: %w", err)
		}
		if slices.ContainsFunc(begun, func(m imports.Move) bool { return outside(m.SourceDir) || outside(m.TargetDir) }) {
			logger.Log.Warn("imports: an unfinished move is outside the data folder, not moving anything", "dataDir", dataDir)
			return nil, nil
		}
	}
	return imports.NewMover(noticeJournal{a.store, a}, a.usableImportsDir, sources,
		filepath.Join(layout.Config, "imports-move.lock"), a.discardDuplicatePlaceholders), nil
}

// discardDuplicatePlaceholders removes the files that hold a name after a crash
// while duplicates or rejects were moved. Their text names the old path, so after a move they would
// no longer be recognised.
func (a *App) discardDuplicatePlaceholders(dir string) error {
	moves, err := a.store.DuplicateMovesBelow(dir)
	if err != nil {
		return err
	}
	for _, m := range moves {
		// The last pair is an undo that stopped before it saved its names.
		for _, pair := range [][2]string{
			{m.MovedPath, m.OriginalPath},
			{m.MovedPath, m.RestorePath},
			{m.RestorePath, m.MovedPath},
			{m.OriginalPath, m.MovedPath},
		} {
			if pair[0] == "" || pair[1] == "" {
				continue
			}
			if _, err := filemove.DiscardUnfinished(pair[0], pair[1], filepath.Base(filepath.Dir(m.MovedPath))); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) setImportsMoveProblems(problems []string) {
	a.importsMove.mu.Lock()
	defer a.importsMove.mu.Unlock()
	a.importsMove.problems = problems
}

// moveImportsAtStartup renames what can be renamed. A failure is reported and
// does not stop the app.
func (a *App) moveImportsAtStartup(ctx context.Context) {
	if !a.importsMu.TryLock() {
		return
	}
	defer a.importsMu.Unlock()
	resume, ok := a.locks.TryPause()
	if !ok {
		return
	}
	defer resume()
	// The ratings go into their files first, and none is written during the move.
	if err := a.locks.Files.LockContext(ctx); err != nil {
		return
	}
	defer a.locks.Files.Unlock()
	a.ratings.WriteWaiting(ctx)

	mover, err := a.importsMover()
	if mover == nil {
		if err != nil {
			logger.Log.Error("imports: cannot move earlier imports", "error", err)
		}
		return
	}
	if ask, err := a.asksBeforeMove(); ask || err != nil {
		if err != nil {
			logger.Log.Error("imports: cannot move earlier imports", "error", err)
		}
		return
	}
	// The next start goes on.
	stalled, err := a.importsDriveStalled()
	if err != nil {
		logger.Log.Error("imports: cannot move earlier imports", "error", err)
		return
	}
	if stalled {
		logger.Log.Warn("imports: not moving earlier imports, a drive is not answering")
		return
	}
	res, err := mover.MoveByRename(ctx)
	if err != nil {
		logger.Log.Error("imports: moving earlier imports failed", "error", err)
		res.Problems = append(res.Problems, err.Error())
	}
	a.setImportsMoveProblems(res.Problems)
}

// importsDriveStalled reports whether a rating file of a folder that the move
// reads or writes is still being written. That call can finish at any time, and
// must not do so into a folder that has moved in between.
func (a *App) importsDriveStalled() (bool, error) {
	dirs, err := a.earlierImportsDirs()
	if err != nil {
		return false, err
	}
	target, _, err := a.importsDir()
	if err != nil {
		return false, err
	}
	dirs = append(dirs, target)
	// An unfinished move is continued too, and its folders can be others, such as
	// after the cache folder was changed.
	begun, err := a.store.Pending()
	if err != nil {
		return false, fmt.Errorf("read the unfinished moves: %w", err)
	}
	for _, m := range begun {
		dirs = append(dirs, m.SourceDir, m.TargetDir)
	}
	return slices.ContainsFunc(dirs, a.ratings.DriveStalled), nil
}

// asksBeforeMove reports whether earlier imports must wait for the user because a
// sync service would upload them. Once a move has begun, the user has agreed.
func (a *App) asksBeforeMove() (bool, error) {
	dir, _, err := a.importsDir()
	if err != nil {
		return false, err
	}
	provider := imports.SyncProvider(dir)
	if provider == "" {
		return false, nil
	}
	begun, err := a.store.Pending()
	if err != nil {
		return false, fmt.Errorf("read the unfinished moves: %w", err)
	}
	logger.Log.Info("imports: the imports folder is synced", "provider", provider, "movesBegun", len(begun))
	return len(begun) == 0, nil
}

// clearImportSources removes originals that an earlier run copied but did not
// get to remove.
func (a *App) clearImportSources(ctx context.Context) {
	if !a.importsMu.TryLock() {
		return
	}
	defer a.importsMu.Unlock()
	mover, err := a.importsMover()
	if mover == nil {
		if err != nil {
			logger.Log.Error("imports: cannot remove old folders", "error", err)
		}
		return
	}
	moves, err := a.store.Pending()
	if err != nil || !slices.ContainsFunc(moves, func(m imports.Move) bool { return m.State == imports.StateRecorded }) {
		if err != nil {
			logger.Log.Error("imports: cannot read unfinished moves", "error", err)
		}
		return
	}
	job := a.jobs.Start(jobImportsMove, "", unitBytes, nil)
	var jobErr error
	defer job.Finish(ctx, &jobErr)
	res, err := mover.ClearSources(ctx)
	if err != nil {
		logger.Log.Error("imports: removing old folders failed", "error", err)
		res.Problems = append(res.Problems, err.Error())
		jobErr = err
	}
	if len(res.Problems) > 0 {
		job.Problem("Some old folders of imported photos could not be removed.")
	}
	a.importsMove.mu.Lock()
	defer a.importsMove.mu.Unlock()
	a.importsMove.problems = append(a.importsMove.problems, res.Problems...)
}

// GetImportsMove returns what has been moved and what still has to be.
func (a *App) GetImportsMove() (status ImportsMoveStatus, err error) {
	_, end, err := a.begin("import move status")
	if err != nil {
		return ImportsMoveStatus{}, err
	}
	defer end(&err)

	status = ImportsMoveStatus{Moved: []ImportsFolderMove{}, Problems: []string{}}
	dir, _, err := a.importsDir()
	if err != nil {
		return status, err
	}
	status.TargetDir = dir
	status.SyncProvider = imports.SyncProvider(dir)
	status.Running = a.importsMove.copying.Load()

	a.importsMove.mu.Lock()
	status.Moved = a.importsMoveNotice()
	status.Problems = append(status.Problems, a.importsMove.problems...)
	a.importsMove.mu.Unlock()

	mover, err := a.importsMover()
	if mover == nil {
		return status, err
	}
	waiting, err := mover.Waiting(dir)
	if err != nil {
		return status, err
	}
	for _, folder := range waiting {
		status.PendingPhotos += folder.Files
		status.PendingBytes += folder.Bytes
	}
	return status, nil
}

// MoveImports copies the folders that could not be renamed, then removes their
// originals.
func (a *App) MoveImports() (err error) {
	appCtx, end, err := a.begin("moving earlier imports")
	if err != nil {
		return err
	}
	defer end(&err)

	if !a.importsMu.TryLock() {
		return errImportsBusy
	}
	defer a.importsMu.Unlock()
	// Find Duplicates must not move files that are being copied.
	resume, ok := a.locks.TryPause()
	if !ok {
		return userError("The search for similar shots is still running. Try again when it has finished.")
	}
	defer resume()
	// The ratings go into their files first, and none is written during the move.
	if err := a.locks.Files.LockContext(appCtx); err != nil {
		return fmt.Errorf("failed to wait for the files: %w", err)
	}
	defer a.locks.Files.Unlock()
	a.ratings.WriteWaiting(appCtx)
	mover, err := a.importsMover()
	if err != nil {
		return err
	}
	if mover == nil {
		return userError("CullSnap is still starting. Try again in a moment.")
	}
	stalled, err := a.importsDriveStalled()
	if err != nil {
		return err
	}
	if stalled {
		return ratings.ErrDriveNotAnswering
	}

	ctx, cancel := context.WithCancel(appCtx)
	defer cancel()
	a.importsMove.mu.Lock()
	a.importsMove.cancel = cancel
	a.importsMove.problems = nil
	a.importsMove.mu.Unlock()
	a.importsMove.copying.Store(true)
	defer a.importsMove.copying.Store(false)
	// An analysis saves its results under the paths it started with. countAnalysis
	// counts it before it looks at copying, so one of the two always notices.
	if a.analysesRunning.Load() > 0 {
		return userError("Photos are being analyzed. Try again when that has finished.")
	}
	job := a.jobs.Start(jobImportsMove, "", unitBytes, cancel)
	defer job.Finish(ctx, &err)

	var last time.Time
	res, err := mover.MoveByCopy(ctx, func(done, total int64) {
		job.Progress(done, total, "")
		if done < total && time.Since(last) < progressInterval {
			return
		}
		last = time.Now()
		a.emit("imports-move-progress", map[string]int64{"done": done, "total": total})
	})
	// Folders that were committed before an error or a cancel still get cleared.
	cleared, clearErr := mover.ClearSources(appCtx)
	a.setImportsMoveProblems(append(res.Problems, cleared.Problems...))
	if len(res.Problems)+len(cleared.Problems) > 0 {
		job.ReportFailures(ctx, len(res.Moved), "Some imported photos could not be moved.")
	}

	moved := []ImportsFolderMove{}
	for _, m := range res.Moved {
		moved = append(moved, ImportsFolderMove{From: m.From, To: m.To})
	}
	// Before the event, so that the window does not read it as still running.
	a.importsMove.copying.Store(false)
	a.emit("imports-moved", map[string]any{"moved": moved})

	// Cancelled by the user or by closing the app. The next start goes on.
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	if errors.Is(clearErr, context.Canceled) {
		clearErr = nil
	}
	err = errors.Join(err, clearErr)
	if errors.Is(err, imports.ErrBusy) {
		return userError("Another CullSnap window is moving the imported photos.")
	}
	if err != nil {
		logger.Log.Error("imports: move failed", "error", err)
	}
	return err
}

// CancelImportsMove stops a running copy. The originals stay where they are.
func (a *App) CancelImportsMove() error {
	a.importsMove.mu.Lock()
	defer a.importsMove.mu.Unlock()
	if a.importsMove.cancel != nil {
		logger.Log.Info("imports: move cancelled")
		a.importsMove.cancel()
	}
	return nil
}
