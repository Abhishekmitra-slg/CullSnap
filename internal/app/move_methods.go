package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/moves"
	"cullsnap/internal/review"
	"slices"
)

// movesDeps is what the service that moves photos aside gets from the app.
func (a *App) movesDeps() moves.Deps {
	return moves.Deps{
		Store:   a.store,
		Ratings: a.ratings,
		Locks:   &a.locks,
		Jobs:    &a.jobs,
		Host:    &a.work,
		ThumbDir: func() string {
			if a.thumbCache == nil {
				return ""
			}
			return a.thumbCache.CacheDir()
		},
		KeeperScores: func() dedupe.AIScoreFunc {
			if !a.config().AIScoringEnabled || !a.analyzer.LocalScoring() {
				return nil
			}
			return a.analysis.ComparableScores
		},
	}
}

// CancelDeduplicate allows the frontend to abort an ongoing deduplication process.
func (a *App) CancelDeduplicate() {
	a.locks.CancelRun()
}

// CheckDedupStatus checks if a directory has an existing "duplicates" subfolder
// and returns its contents. This allows the frontend to auto-detect previous
// dedup results without re-running the process.
func (a *App) CheckDedupStatus(dirPath string) (_ *moves.DedupStatus, err error) {
	_, end, err := a.begin("duplicates check")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.Status(dirPath)
}

// FindDuplicates runs perceptual hashing, quality scoring and sorting, and
// returns the moves it proposes. It does not move anything: the user reviews the
// result first, and MoveDuplicates then carries it out.
func (a *App) FindDuplicates(path string, similarityThreshold int) (_ *moves.DedupeResult, err error) {
	ctx, end, err := a.begin("duplicate scan")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.FindDuplicates(ctx, path, similarityThreshold)
}

// MoveDuplicates moves photos that the user confirmed into "duplicates" folders.
// Every path must be in one of the groups that GetSimilarGroups returns for
// dirPath and belong to a photo that is not meant to stay.
func (a *App) MoveDuplicates(dirPath string, paths []string) (_ *moves.MoveDuplicatesResult, err error) {
	ctx, end, err := a.begin("duplicate move")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	result, err := a.moves.MoveDuplicates(ctx, dirPath, paths)
	if result != nil && len(result.Moved) > 0 {
		a.movedForRequest(actions.AskSimilar, dirPath, len(result.Moved))
	}
	return result, err
}

// UndoDuplicateMove puts the most recently moved batch for dirPath back where it
// came from. It works after a restart because moves are recorded in the database.
func (a *App) UndoDuplicateMove(dirPath string) (_ *moves.UndoDuplicatesResult, err error) {
	ctx, end, err := a.begin("undo of a duplicate move")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.UndoDuplicateMove(ctx, dirPath)
}

// GetSimilarGroups returns the groups of similar shots that the last search of
// dirPath found, as they are on disk now.
func (a *App) GetSimilarGroups(dirPath string) (_ []moves.SimilarGroup, err error) {
	ctx, end, err := a.begin("similar shots")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.SimilarGroups(ctx, dirPath)
}

// SetSimilarKeep says whether the photo that photoPath belongs to stays when the
// others of its group are moved. One photo of every group always stays.
func (a *App) SetSimilarKeep(dirPath, photoPath string, keep bool) (err error) {
	ctx, end, err := a.begin("choice of the photo that stays")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.moves.SetSimilarKeep(ctx, dirPath, photoPath, keep); err != nil {
		return err
	}
	if keep {
		a.changedForRequest(actions.AskKeep, func(d review.Detail) bool { return slices.Contains(d.Files, photoPath) })
	}
	return nil
}

// GetRejectUndoCount returns how many files UndoRejectMove would put back. Unlike
// PlanRejects it reads no disk and leaves the last plan valid, so the window can
// ask after every move and undo.
func (a *App) GetRejectUndoCount(dirPath string) (_ int, err error) {
	_, end, err := a.begin("counting moved rejects")
	if err != nil {
		return 0, err
	}
	defer end(&err)
	return a.moves.RejectUndoCount(dirPath)
}

// PlanRejects lists what moving the rejected photos below dirPath would do. With
// withPartners the RAW or JPEG partner of a rejected photo moves too, unless it
// is picked. The rejected files in leave stay: the window shows a RAW and its JPEG
// as one photo, which is not rejected while only one of the two is.
func (a *App) PlanRejects(dirPath string, withPartners bool, leave []string) (_ *moves.RejectPlan, err error) {
	ctx, end, err := a.begin("planning the move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.PlanRejects(ctx, dirPath, withPartners, leave)
}

// MoveRejects moves the photos of a plan into the "CullSnap Rejects" subfolder of
// their folder. Nothing is deleted, and UndoRejectMove brings them back.
func (a *App) MoveRejects(dirPath, planID string) (_ *moves.MoveRejectsResult, err error) {
	ctx, end, err := a.begin("move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	result, err := a.moves.MoveRejects(ctx, dirPath, planID)
	if result != nil && len(result.Moved) > 0 {
		a.movedForRequest(actions.AskRejects, dirPath, len(result.Moved))
	}
	return result, err
}

// UndoRejectMove puts the most recently moved rejects of dirPath back where they
// came from. It works after a restart.
func (a *App) UndoRejectMove(dirPath string) (_ *moves.UndoDuplicatesResult, err error) {
	ctx, end, err := a.begin("undo of a move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.moves.UndoRejectMove(ctx, dirPath)
}

// CancelRejects stops a move or an undo of rejects after the current photo.
func (a *App) CancelRejects() {
	a.CancelDeduplicate()
}
