package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
	"slices"
)

// SetMarks changes the flags and stars of files, each only if it still has the
// value the window saw, and returns the paths it left out. It exists for undo and
// redo, where one step holds a different value per file and two calls could leave
// it half done. Stars that are written reach the .xmp files like any other
// rating. Those left out are not queued, or a rating made in another program
// could be overwritten. For the same reason an undo never answers a question
// about which stars count.
func (a *App) SetMarks(sessionID string, changes []storage.MarkChange) (left []string, err error) {
	_, end, err := a.begin("changing marks")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	// A suggestion is about the file that was looked at. This is checked here,
	// because the database must not wait for a drive.
	changes, gone, err := a.withoutGone(changes)
	if err != nil {
		return nil, err
	}
	rated := make([]string, 0, len(changes))
	for i := range changes {
		if changes[i].SetStars {
			rated = append(rated, changes[i].Path)
		}
	}
	by, err := a.store.Person()
	if err != nil {
		return nil, err
	}
	left, err = a.store.ChangeMarks(by, sessionID, changes)
	if err != nil {
		return nil, fmt.Errorf("failed to change the marks of %d files: %w", len(changes), err)
	}
	logger.Log.Debug("app: changed marks", "files", len(changes), "left", len(left))
	a.tellApplied(changes)
	// Also for applied suggestions: the person was shown no question about which
	// stars count, so this answers none.
	a.ratings.RatedByUndo(slices.DeleteFunc(rated, func(path string) bool { return slices.Contains(left, path) }))
	return append(left, gone...), nil
}

// tellApplied has the cards of the applied suggestions show how they stand now.
func (a *App) tellApplied(changes []storage.MarkChange) {
	told := map[int64]bool{}
	for i := range changes {
		if run := changes[i].Proposal; run != 0 && !told[run] {
			told[run] = true
			a.review.Applied(run)
		}
	}
}

// withoutGone takes out the changes that apply a suggestion to a file that is
// gone or is another one now, and returns their paths.
func (a *App) withoutGone(changes []storage.MarkChange) (kept []storage.MarkChange, gone []string, err error) {
	applied := map[int64][]string{}
	for i := range changes {
		if run := changes[i].Proposal; run != 0 {
			applied[run] = append(applied[run], changes[i].Path)
		}
	}
	runs := make(map[int64]map[string]bool, len(applied))
	for run, paths := range applied {
		if runs[run], err = a.review.Gone(run, paths); err != nil {
			return nil, nil, fmt.Errorf("failed to check the suggested photos: %w", err)
		}
	}
	kept = make([]storage.MarkChange, 0, len(changes))
	for _, change := range changes {
		if change.Proposal == 0 {
			kept = append(kept, change)
			continue
		}
		if runs[change.Proposal][change.Path] {
			gone = append(gone, change.Path)
			continue
		}
		kept = append(kept, change)
	}
	return kept, gone, nil
}
