package app

import "fmt"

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
