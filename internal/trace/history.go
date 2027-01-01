package trace

import (
	"cullsnap/internal/logger"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Action is what a line of history says happened.
type Action string

// The actions of the history. The values that go with them are made by CullSnap
// and never hold text of a model.
const (
	ActionScored    Action = "scored"
	ActionFaces     Action = "faces"
	ActionDescribed Action = "described"
	ActionRanked    Action = "ranked"
	ActionFlag      Action = "flag"
	ActionStars     Action = "stars"
	ActionKeep      Action = "keep"
	ActionSuggested Action = "suggested"
	ActionDismissed Action = "dismissed"
	ActionMoved     Action = "moved"
	ActionMovedBack Action = "moved_back"
	ActionNotMoved  Action = "not_moved"
	// ActionMissing: the photo was moved, and somebody else took it away.
	ActionMissing       Action = "missing"
	ActionExported      Action = "exported"
	ActionCleared       Action = "cleared"
	ActionPeople        Action = "people"
	ActionRecordCleared Action = "record_cleared"
)

var actions = map[Action]bool{
	ActionScored: true, ActionFaces: true, ActionDescribed: true, ActionRanked: true, ActionFlag: true,
	ActionStars: true, ActionKeep: true, ActionSuggested: true, ActionDismissed: true, ActionMoved: true,
	ActionMovedBack: true, ActionNotMoved: true, ActionMissing: true, ActionExported: true, ActionCleared: true,
	ActionPeople: true, ActionRecordCleared: true,
}

// Entry is one line of history.
type Entry struct {
	// Path of the photo, "" for a line about the folder of the run.
	Path   string
	Action Action
	Value  string
	// Was is the value that was replaced, and WasSource who had made it.
	Was       string
	WasSource int64
	// WasApproved says that the person had applied what that source proposed, so
	// that undo can give the mark back as it was.
	WasApproved bool
	// Answers is the line this one decides or undoes.
	Answers int64
}

// Record adds lines of history for what by did, and returns their ids. It is the
// only place that writes the history.
func Record(tx *sql.Tx, by By, entries ...Entry) ([]int64, error) {
	if err := by.Check(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	insert, err := tx.Prepare(`INSERT INTO photo_history
		(at, photo_id, source_id, run_id, action, value, was, was_source, was_approved, answers)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare the history: %w", err)
	}
	defer func() { _ = insert.Close() }() //nolint:errcheck // the transaction reports what matters

	at := time.Now().UnixMilli()
	ids := make([]int64, 0, len(entries))
	photos := map[string]int64{"": 0}
	for _, e := range entries {
		if !actions[e.Action] {
			return nil, fmt.Errorf("failed to record history: unknown action %q", e.Action)
		}
		photo, known := photos[e.Path]
		if !known {
			if photo, err = photoID(tx, e.Path); err != nil {
				return nil, err
			}
			photos[e.Path] = photo
		}
		result, err := insert.Exec(at, photo, by.source, by.run, string(e.Action), e.Value, e.Was, e.WasSource, e.WasApproved, e.Answers)
		if err != nil {
			return nil, fmt.Errorf("failed to record history: %w", err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("failed to read the id of a line of history: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// knownPhoto returns the id of the photo that has a path now, 0 if the history
// knows none.
func knownPhoto(tx *sql.Tx, path string) (int64, error) {
	var id int64
	err := tx.QueryRow(`SELECT id FROM history_photos WHERE path = ? AND gone = 0`, path).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to look up a photo of the history: %w", err)
	}
	return id, nil
}

// photoID is knownPhoto, and adds the photo that is not known.
func photoID(tx *sql.Tx, path string) (int64, error) {
	id, err := knownPhoto(tx, path)
	if err != nil || id != 0 {
		return id, err
	}
	result, err := tx.Exec(`INSERT INTO history_photos (path) VALUES (?)`, path)
	if err != nil {
		return 0, fmt.Errorf("failed to add a photo to the history: %w", err)
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to read the id of a photo: %w", err)
	}
	return id, nil
}

// maxLines bounds the history. A million lines of about 50,000 photos take about
// 100 MB. A variable so that tests can reach the bound.
var maxLines int64 = 1_000_000

// Prune drops the oldest lines beyond the bound. Ids have no gaps at the old
// end, so nothing is counted. Runs and sources stay: they are few.
func Prune(tx *sql.Tx) error {
	result, err := tx.Exec(`DELETE FROM photo_history WHERE id <= (SELECT MAX(id) FROM photo_history) - ?`, maxLines)
	if err != nil {
		return fmt.Errorf("failed to drop old history: %w", err)
	}
	dropped, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to count dropped history: %w", err)
	}
	if dropped == 0 {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM history_photos WHERE id NOT IN (SELECT photo_id FROM photo_history)`); err != nil {
		return fmt.Errorf("failed to drop photos without history: %w", err)
	}
	logger.Log.Debug("trace: old history dropped", "lines", dropped)
	return nil
}

// Clear deletes the record and notes that by did so. Runs that the count of use
// needs stay, without their folder. Suggestions that still wait stay with their
// runs and folders, as the person has yet to decide about them, and so do runs
// that are not over.
func Clear(tx *sql.Tx, by By) error {
	if err := by.Check(); err != nil {
		return err
	}
	// Today's calls stay, as the limits of a day count them. They name no photo.
	year, month, day := time.Now().Date()
	if _, err := tx.Exec(`DELETE FROM agent_actions WHERE at < ?`,
		time.Date(year, month, day, 0, 0, 0, 0, time.Local).Unix()); err != nil {
		return fmt.Errorf("failed to clear the record: %w", err)
	}
	for _, query := range []string{
		`DELETE FROM photo_history`,
		`DELETE FROM history_photos`,
		`DELETE FROM agent_suggestions WHERE state <> 'open'`,
		// Their lines are gone with the others, and are written anew if needed.
		`UPDATE agent_suggestions SET history_id = 0`,
		`UPDATE ai_runs SET dir = '' WHERE id NOT IN (SELECT run_id FROM agent_suggestions)`,
		`DELETE FROM ai_runs WHERE ledger_run = '' AND ended_at <> 0
			AND id NOT IN (SELECT run_id FROM agent_suggestions)
			AND id NOT IN (SELECT run_id FROM agent_turns)
			AND id NOT IN (SELECT run_id FROM agent_actions)`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to clear the record: %w", err)
		}
	}
	// The run that cleared may be gone with the others.
	by.run = 0
	if _, err := Record(tx, by, Entry{Action: ActionRecordCleared}); err != nil {
		return err
	}
	logger.Log.Info("trace: the record of who did what was cleared")
	return nil
}

// MakerOf returns who had made value, the last time it was replaced on the photo
// at path. It is read from what was replaced and not from who wrote a line,
// because a line of an undo is written by the person who undoes and gives the
// mark back to another. found is false where the history never saw the value
// replaced.
func MakerOf(tx *sql.Tx, path string, action Action, value string) (source int64, approved, found bool, err error) {
	photo, err := knownPhoto(tx, path)
	if err != nil || photo == 0 {
		return 0, false, false, err
	}
	err = tx.QueryRow(`SELECT was_source, was_approved FROM photo_history WHERE photo_id = ? AND action = ? AND was = ?
		ORDER BY id DESC LIMIT 1`, photo, string(action), value).Scan(&source, &approved)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, fmt.Errorf("failed to look up who had made a mark: %w", err)
	}
	return source, approved, true, nil
}
