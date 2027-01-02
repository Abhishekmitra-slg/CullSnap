package app

import (
	"cullsnap/internal/logger"
	"fmt"
	"slices"
)

// historyPage is how many lines of a photo's record one call returns: enough for
// the window to show a few and to tell whether there are earlier ones.
const historyPage = 50

// HistoryLine is one thing that was done to a photo, and who did it. The window
// makes the sentence: none of these fields holds text of a model.
type HistoryLine struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"` // Unix milliseconds
	Action string `json:"action"`
	Value  string `json:"value"`
	// Kind is "own", "provider", "assistant", "connection", or "person" or "file"
	// for a line that deletes a result.
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// GetPhotoHistory returns what AI did to the photo, newest first, a page at a
// time. before is the id of the oldest line that the window has, 0 for the first
// page.
func (a *App) GetPhotoHistory(path string, before int64) (_ []HistoryLine, err error) {
	_, end, err := a.begin("photo history")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	// Only for folders that are open, like everything else about a photo.
	if a.PathAllowed == nil || !a.PathAllowed(path) {
		return nil, fmt.Errorf("%s is not in a folder that is open", path)
	}
	rows, err := a.store.AIHistory(path, before, historyPage)
	if err != nil {
		return nil, err
	}
	lines := make([]HistoryLine, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		lines = append(lines, HistoryLine{
			ID: row.ID, At: row.At, Action: string(row.Action), Value: row.Value,
			Kind: string(row.Source.Kind), Name: row.Source.Name, Model: row.Source.Model,
		})
	}
	return lines, nil
}

// RunLine is one piece of work of an AI, as Activity lists it.
type RunLine struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	// Folder is "" where the record no longer names one.
	Folder  string `json:"folder"`
	At      int64  `json:"at"`      // Unix milliseconds
	Outcome string `json:"outcome"` // "" for a run that did not end
	Photos  int    `json:"photos"`
	// Source is the kind of the maker, Name and Model what it is called.
	Source string `json:"source"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	// CostUSD is too low where CostKnown is false. Both are only about runs with
	// Tokens above 0.
	CostUSD   float64 `json:"costUSD"`
	CostKnown bool    `json:"costKnown"`
	Tokens    int64   `json:"tokens"`
	// CountedLater says that the use is shown with a later part of the same run.
	CountedLater bool `json:"countedLater"`
}

// runPage is how many runs one call returns.
const runPage = 50

// GetAIRuns returns the work that AI did, newest first. before is 0 for the
// newest, or the id of the oldest run already shown.
func (a *App) GetAIRuns(before int64) (_ []RunLine, err error) {
	_, end, err := a.begin("runs of AI")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	rows, err := a.store.AIRuns(before, runPage)
	if err != nil {
		return nil, err
	}
	running := a.runningPaidRuns()
	lines := make([]RunLine, len(rows))
	for i := range rows {
		run := &rows[i]
		// As in countHeld: what is still held for a run that is over may have
		// been billed, and the budget counts it.
		if !slices.Contains(running, run.LedgerRun) {
			run.Cost += run.HeldCost
			run.Tokens += run.HeldTokens
		}
		lines[i] = RunLine{
			ID: run.ID, Kind: string(run.Kind), Folder: run.Dir, At: run.StartedAt * 1000,
			Outcome: string(run.Outcome), Photos: run.Photos,
			Source: string(run.Source.Kind), Name: run.Source.Name, Model: run.Source.Model,
			CostUSD: usd(run.Cost), CostKnown: !run.Unpriced, Tokens: run.Tokens,
			CountedLater: run.CountedLater,
		}
	}
	logger.Log.Debug("app: runs of AI listed", "before", before, "runs", len(lines))
	return lines, nil
}

// GetRunPhotos returns the photos of a run that are in a folder that is open.
func (a *App) GetRunPhotos(run int64) (_ []string, err error) {
	_, end, err := a.begin("photos of a run")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	paths, err := a.store.RunPhotos(run)
	if err != nil {
		return nil, err
	}
	open := []string{}
	for _, path := range paths {
		if a.PathAllowed != nil && a.PathAllowed(path) {
			open = append(open, path)
		}
	}
	logger.Log.Debug("app: photos of a run", "run", run, "recorded", len(paths), "open", len(open))
	return open, nil
}

// MarkMaker says which marks a file has and who gave them: "person",
// "assistant" or "connection", empty where none of them did.
type MarkMaker struct {
	Path    string `json:"path"`
	Flag    string `json:"flag"` // "pick" or "reject" where flagBy is set
	FlagBy  string `json:"flagBy"`
	Stars   int    `json:"stars"`
	StarsBy string `json:"starsBy"`
}

// GetMarkMakers returns who gave the marks of the photos in dir. It is for the
// filter "Marked by". A list, because Wails writes no type for what is only the
// value of a map.
func (a *App) GetMarkMakers(dir string) (_ []MarkMaker, err error) {
	_, end, err := a.begin("who marked")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	makers, err := a.store.MarkMakers(dir)
	if err != nil {
		return nil, err
	}
	out := make([]MarkMaker, 0, len(makers))
	for path, maker := range makers {
		out = append(out, MarkMaker{
			Path: path, Flag: string(maker.Flag), FlagBy: string(maker.FlagBy),
			Stars: maker.Stars, StarsBy: string(maker.StarsBy),
		})
	}
	logger.Log.Debug("app: who marked read", "photos", len(out))
	return out, nil
}
