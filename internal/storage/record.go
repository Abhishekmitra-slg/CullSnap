package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
)

// Person returns who a key or click at the window is recorded as. Every method
// that writes a result asks for it, or for a run, so that no caller can write
// without saying who acts.
func (s *SQLiteStore) Person() (by trace.By, err error) {
	err = s.inTransaction(func(tx *sql.Tx) error {
		by, err = trace.Person(tx)
		return err
	})
	if err != nil {
		return trace.By{}, fmt.Errorf("failed to name the person: %w", err)
	}
	return by, nil
}

// CullSnap returns who the app's own upkeep is recorded as: work that nobody
// clicked for, such as dropping what a changed file made untrue.
func (s *SQLiteStore) CullSnap() (by trace.By, err error) {
	err = s.inTransaction(func(tx *sql.Tx) error {
		by, err = trace.CullSnap(tx)
		return err
	})
	if err != nil {
		return trace.By{}, fmt.Errorf("failed to name the app: %w", err)
	}
	return by, nil
}

// StartRun records that a piece of work begins, and returns who does it.
func (s *SQLiteStore) StartRun(run trace.NewRun) (by trace.By, err error) {
	err = s.inTransaction(func(tx *sql.Tx) error {
		by, err = trace.StartRun(tx, run)
		return err
	})
	if err != nil {
		return trace.By{}, fmt.Errorf("failed to start the record of a run: %w", err)
	}
	return by, nil
}

// EndRun records how a run ended, and drops history beyond its bound: here, so
// that no write of one photo pays for it.
func (s *SQLiteStore) EndRun(by trace.By, outcome trace.Outcome, photos int) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		if err := trace.EndRun(tx, by, outcome, photos); err != nil {
			return err
		}
		return trace.Prune(tx)
	})
	if err != nil {
		return fmt.Errorf("failed to end the record of a run: %w", err)
	}
	return nil
}

// record is inTransaction for a change of a result: it is refused before
// anything is read unless somebody is named for it.
func (s *SQLiteStore) record(by trace.By, change func(tx *sql.Tx) error) error {
	if err := by.Check(); err != nil {
		return err
	}
	return s.inTransaction(change)
}

// recordCleared writes a line for every photo whose result is about to be
// deleted. query selects the path and the maker of each, and runs before the
// delete, in the same transaction.
func recordCleared(tx *sql.Tx, by trace.By, what trace.What, why trace.Why, query string, args ...any) (err error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return fmt.Errorf("failed to find what is cleared: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close the query of what is cleared: %w", closeErr)
		}
	}()
	var entries []trace.Entry
	for rows.Next() {
		entry := trace.Entry{Action: trace.ActionCleared, Value: trace.ClearedValue(what, why)}
		if err := rows.Scan(&entry.Path, &entry.WasSource); err != nil {
			return fmt.Errorf("failed to read what is cleared: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read what is cleared: %w", err)
	}
	_, err = trace.Record(tx, by, entries...)
	return err
}

// The queries that find what a delete is about to clear. Each is followed by
// its WHERE clause.
const (
	clearedScores       = `SELECT photo_path, source_id FROM ai_scores `
	clearedFaces        = `SELECT photo_path, MAX(source_id) FROM face_detections `
	clearedDescriptions = `SELECT photo_path, source_id FROM vlm_scores `
	clearedRankings     = `SELECT photo_path, source_id FROM vlm_rankings `
	byPhoto             = ` GROUP BY photo_path`
	// The rankings of every group that the photo is in go with it.
	inGroupOfPhoto = `WHERE (folder_path, group_label) IN
		(SELECT folder_path, group_label FROM vlm_rankings WHERE photo_path = ?)`
)

// optionalRow reports whether a query for one row found one.
func optionalRow(row *sql.Row, dest ...any) (bool, error) {
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
