package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MoveKind says why a file was moved. Each kind is undone on its own.
type MoveKind string

// The kinds of moves.
const (
	MoveDuplicate MoveKind = "duplicate"
	MoveReject    MoveKind = "reject"
)

// DuplicateMove is one file that CullSnap moved aside and can still move back.
type DuplicateMove struct {
	ID           int64
	OriginalPath string
	MovedPath    string
	Size         int64
	// RestorePath is where an undo that has started puts the file, or empty. It
	// lets the undo continue with the same names after a crash.
	RestorePath string
	// BatchID is the time of the batch in nanoseconds. GetLastMoves and MovedFrom
	// set it.
	BatchID int64
}

// RecordDuplicateMove stores a move so that it can be undone after a restart.
// Moves that the user confirmed together share a batchID.
func (s *SQLiteStore) RecordDuplicateMove(by trace.By, batchID int64, folderPath, originalPath, movedPath string, size int64) (int64, error) {
	return s.RecordMove(by, MoveDuplicate, batchID, folderPath, originalPath, movedPath, size)
}

// RecordMove is RecordDuplicateMove for a move of any kind.
func (s *SQLiteStore) RecordMove(by trace.By, kind MoveKind, batchID int64, folderPath, originalPath, movedPath string, size int64) (id int64, err error) {
	value := "duplicates"
	if kind == MoveReject {
		value = "rejects"
	}
	err = s.record(by, func(tx *sql.Tx) error {
		res, err := tx.Exec(
			`INSERT INTO duplicate_moves (kind, batch_id, folder_path, original_path, moved_path, size) VALUES (?, ?, ?, ?, ?, ?)`,
			kind, batchID, folderPath, originalPath, movedPath, size,
		)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = trace.Record(tx, by, trace.Entry{Path: originalPath, Action: trace.ActionMoved, Value: value})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("failed to record duplicate move: %w", err)
	}
	return id, nil
}

// MoveEnd says why a move leaves the journal.
type MoveEnd int

// The ways a move ends.
const (
	// MovedBack: the file is at its old place again.
	MovedBack MoveEnd = iota + 1
	// NotMoved: the move never happened.
	NotMoved
	// MovedAndGone: the file was moved, and is not where it was moved to.
	MovedAndGone
)

// EndMove removes a move from the journal and records how it ended. The line is
// written on the photo that has the path at now: an undo can give a photo another
// name. "" for the path it was moved from.
func (s *SQLiteStore) EndMove(by trace.By, id int64, end MoveEnd, at string) error {
	action := trace.ActionMovedBack
	switch end {
	case MovedBack:
	case NotMoved:
		action = trace.ActionNotMoved
	case MovedAndGone:
		action = trace.ActionMissing
	default:
		return fmt.Errorf("failed to end a move: unknown end %d", end)
	}
	err := s.record(by, func(tx *sql.Tx) error {
		var path string
		found, err := optionalRow(tx.QueryRow(`SELECT original_path FROM duplicate_moves WHERE id = ?`, id), &path)
		if err != nil || !found {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM duplicate_moves WHERE id = ?`, id); err != nil {
			return err
		}
		if at != "" {
			path = at
		}
		_, err = trace.Record(tx, by, trace.Entry{Path: path, Action: action})
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to delete duplicate move: %w", err)
	}
	return nil
}

// SetDuplicateRestorePath stores where an undo is about to put a file. An empty path
// means that the undo did not happen.
func (s *SQLiteStore) SetDuplicateRestorePath(id int64, restorePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.db.Exec(`UPDATE duplicate_moves SET restore_path = ? WHERE id = ?`, restorePath, id); err != nil {
		return fmt.Errorf("failed to store restore path: %w", err)
	}
	return nil
}

// GetLastDuplicateMoves returns the most recent batch of moved duplicates for a
// folder, newest first, or an empty slice if there is nothing to undo.
func (s *SQLiteStore) GetLastDuplicateMoves(folderPath string) ([]DuplicateMove, error) {
	return s.GetLastMoves(MoveDuplicate, folderPath)
}

// GetLastMoves is GetLastDuplicateMoves for moves of any kind.
func (s *SQLiteStore) GetLastMoves(kind MoveKind, folderPath string) (moves []DuplicateMove, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(
		`SELECT id, original_path, moved_path, size, restore_path, batch_id FROM duplicate_moves
		 WHERE kind = ?1 AND folder_path = ?2 AND batch_id = (
			SELECT batch_id FROM duplicate_moves WHERE kind = ?1 AND folder_path = ?2 ORDER BY id DESC LIMIT 1
		 ) ORDER BY id DESC`,
		kind, folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query duplicate moves: %w", err)
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("failed to close duplicate moves query: %w", cerr)
		}
	}()

	for rows.Next() {
		var m DuplicateMove
		if err := rows.Scan(&m.ID, &m.OriginalPath, &m.MovedPath, &m.Size, &m.RestorePath, &m.BatchID); err != nil {
			return nil, fmt.Errorf("failed to read duplicate move: %w", err)
		}
		moves = append(moves, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read duplicate moves: %w", err)
	}
	return moves, nil
}

// MovedFrom returns, by original path, the moves of either kind of files below
// dirPath that can still be brought back.
func (s *SQLiteStore) MovedFrom(dirPath string) (moves map[string][]DuplicateMove, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	prefix := strings.TrimSuffix(dirLikePattern(dirPath), "%")
	rows, err := s.db.Query(`SELECT original_path, moved_path, size, batch_id FROM duplicate_moves
		WHERE substr(original_path, 1, length(?1)) = ?1`, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to query moves: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close moves query: %w", closeErr)
		}
	}()
	moves = make(map[string][]DuplicateMove)
	for rows.Next() {
		var m DuplicateMove
		if err := rows.Scan(&m.OriginalPath, &m.MovedPath, &m.Size, &m.BatchID); err != nil {
			return nil, fmt.Errorf("failed to read move: %w", err)
		}
		moves[m.OriginalPath] = append(moves[m.OriginalPath], m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read moves: %w", err)
	}
	return moves, nil
}

// RejectedAt returns when the photo at path was rejected, or the zero time if it
// is not.
func (s *SQLiteStore) RejectedAt(path string) (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	at, err := scanMarkedAt(s.db.QueryRow(`SELECT rejected_at FROM rejected WHERE path = ?`, path), path)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, fmt.Errorf("failed to read when %s was rejected: %w", path, err)
	}
	return at, nil
}

// scanMarkedAt reads the date of a mark. One that is empty or not a date, as in a
// row from an older version or a damaged one, reads as the zero time, older than
// every move, so that it cannot stop an undo or a plan for good.
func scanMarkedAt(row *sql.Row, path string) (time.Time, error) {
	var value any
	if err := row.Scan(&value); err != nil {
		return time.Time{}, err
	}
	var at time.Time
	if err := (storedTime{&at}).Scan(value); err != nil {
		logger.Log.Warn("storage: a mark has no readable date, treating it as old", "path", path, "value", value)
	}
	return at, nil
}

// photoPathColumns are the columns of movedPathColumns that name one photo, so
// that what they hold has to follow the photo when it gets another name. markedAt
// is the column that says when the person marked the photo, or "" for what the app
// found out itself and can find out again.
var photoPathColumns = []struct{ table, column, markedAt string }{
	{"selections", "path", "selected_at"},
	{"rejected", "path", "rejected_at"},
	{"exported", "path", "exported_at"},
	{"ratings", "path", "updated_at"},
	{"ai_scores", "photo_path", ""},
	{"scoring_plugins", "photo_path", ""},
	{"face_clusters", "representative_path", ""},
	{"face_merges", "representative_path", ""},
	{"face_detections", "photo_path", ""},
	{"vlm_scores", "photo_path", ""},
	{"vlm_rankings", "photo_path", ""},
	{"similar_groups", "photo_path", ""},
	{"agent_suggestions", "path", ""},
}

// MovePhotoData gives what is stored about the photo at oldPath to newPath, its
// flag and stars among it. An undo needs this when another file took the old name.
// While that file is there, markedBefore is the time of the move: marks made later
// are about the other file and stay with it. The zero time moves every mark.
func (s *SQLiteStore) MovePhotoData(oldPath, newPath string, markedBefore time.Time) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		if err := forgetRatingFiles(tx, oldPath, newPath); err != nil {
			return err
		}
		for _, c := range photoPathColumns {
			if c.markedAt != "" && !markedBefore.IsZero() {
				// Compared here, because SQLite cannot compare the stored times.
				//nolint:gosec // G201: the names come from a fixed list
				query := fmt.Sprintf(`SELECT %s FROM %s WHERE %s = ?`, c.markedAt, c.table, c.column)
				marked, err := scanMarkedAt(tx.QueryRow(query, oldPath), oldPath)
				switch {
				case errors.Is(err, sql.ErrNoRows):
					continue
				case err != nil:
					return fmt.Errorf("failed to read %s.%s: %w", c.table, c.markedAt, err)
				case marked.After(markedBefore):
					continue
				}
			}
			//nolint:gosec // G201: the names come from a fixed list
			query := fmt.Sprintf(`UPDATE OR REPLACE %s SET %s = ?2 WHERE %[2]s = ?1`, c.table, c.column)
			if _, err := tx.Exec(query, oldPath, newPath); err != nil {
				return fmt.Errorf("failed to rewrite %s.%s: %w", c.table, c.column, err)
			}
		}
		return trace.Rename(tx, oldPath, newPath, markedBefore)
	})
	if err != nil {
		return fmt.Errorf("failed to move the data of %s: %w", oldPath, err)
	}
	return nil
}

// HasMarks reports whether the person's picks, rejects, stars or exports are
// stored under path, whether or not a file is there now.
func (s *SQLiteStore) HasMarks(path string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, c := range photoPathColumns {
		if c.markedAt == "" {
			continue
		}
		var found bool
		//nolint:gosec // G201: the names come from a fixed list
		query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE %s = ?)`, c.table, c.column)
		if err := s.db.QueryRow(query, path).Scan(&found); err != nil {
			return false, fmt.Errorf("failed to look up %s in %s: %w", path, c.table, err)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// CarryMarks brings the marks made on a photo while it was moved away, at
// movedPath, back with it to path. Only marks made after since count: older rows
// at movedPath are about another file that had that name. A pick and a reject
// replace each other, as they do when the person sets them. sessionID is the folder
// that was open for the move: picks are listed by it, so one made while the folder
// moved into was open has to be listed there again.
func (s *SQLiteStore) CarryMarks(movedPath, path, sessionID string, since time.Time) error {
	opposite := map[string]string{"selections": "rejected", "rejected": "selections"}
	err := s.inTransaction(func(tx *sql.Tx) error {
		// Also with no mark to bring back: stars cleared while the photo was away
		// leave no row, and the next file there must not be held to the old ones.
		if err := forgetRatingFiles(tx, movedPath); err != nil {
			return err
		}
		for _, c := range photoPathColumns {
			if c.markedAt == "" {
				continue
			}
			//nolint:gosec // G201: the names come from a fixed list
			query := fmt.Sprintf(`SELECT %s FROM %s WHERE %s = ?`, c.markedAt, c.table, c.column)
			marked, err := scanMarkedAt(tx.QueryRow(query, movedPath), movedPath)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				continue
			case err != nil:
				return fmt.Errorf("failed to read %s.%s: %w", c.table, c.markedAt, err)
			case !marked.After(since):
				continue
			}
			//nolint:gosec // G201: the names come from a fixed list
			query = fmt.Sprintf(`UPDATE OR REPLACE %s SET %s = ?2 WHERE %[2]s = ?1`, c.table, c.column)
			if _, err := tx.Exec(query, movedPath, path); err != nil {
				return fmt.Errorf("failed to rewrite %s.%s: %w", c.table, c.column, err)
			}
			if c.table == "selections" {
				if _, err := tx.Exec(`UPDATE selections SET session_id = ? WHERE path = ?`, sessionID, path); err != nil {
					return fmt.Errorf("failed to list the pick: %w", err)
				}
			}
			if c.table == "ratings" {
				if err := forgetRatingFiles(tx, path); err != nil {
					return err
				}
			}
			if other := opposite[c.table]; other != "" {
				//nolint:gosec // G201: the names come from a fixed list
				query = fmt.Sprintf(`DELETE FROM %s WHERE path = ?`, other)
				if _, err := tx.Exec(query, path); err != nil {
					return fmt.Errorf("failed to clear %s: %w", other, err)
				}
			}
		}
		return trace.Carry(tx, movedPath, path, since)
	})
	if err != nil {
		return fmt.Errorf("failed to carry the marks of %s: %w", movedPath, err)
	}
	return nil
}

// ClearMarks drops the marks made on path for the photo of one batch, which is
// gone. Marks made after batchID are about a file that has the name now. So are
// those made until an earlier move from path that can still be undone: they belong
// to the photo moved then, which gets its reject flag back if it was moved as one.
func (s *SQLiteStore) ClearMarks(by trace.By, path string, batchID int64) error {
	until := time.Unix(0, batchID)
	err := s.record(by, func(tx *sql.Tx) error {
		if err := forgetRatingFiles(tx, path); err != nil {
			return err
		}
		var earlier, earlierReject sql.NullInt64
		err := tx.QueryRow(`SELECT MAX(batch_id), MAX(CASE WHEN kind = ?3 THEN batch_id END) FROM duplicate_moves
			WHERE original_path = ?1 AND batch_id < ?2`, path, batchID, MoveReject).Scan(&earlier, &earlierReject)
		if err != nil {
			return fmt.Errorf("failed to look for an earlier move: %w", err)
		}
		var after time.Time
		if earlier.Valid {
			after = time.Unix(0, earlier.Int64)
		}
		var cleared []int64
		for _, c := range photoPathColumns {
			if c.markedAt == "" {
				continue
			}
			//nolint:gosec // G201: the names come from a fixed list
			query := fmt.Sprintf(`SELECT %s FROM %s WHERE %s = ?`, c.markedAt, c.table, c.column)
			marked, err := scanMarkedAt(tx.QueryRow(query, path), path)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				continue
			case err != nil:
				return fmt.Errorf("failed to read %s.%s: %w", c.table, c.markedAt, err)
			case marked.After(until), earlier.Valid && !marked.After(after):
				continue
			}
			if c.table != "exported" {
				var source int64
				//nolint:gosec // G201: the names come from a fixed list
				query = fmt.Sprintf(`SELECT source_id FROM %s WHERE %s = ?`, c.table, c.column)
				if err := tx.QueryRow(query, path).Scan(&source); err != nil {
					return fmt.Errorf("failed to read who made the mark: %w", err)
				}
				cleared = append(cleared, source)
			}
			//nolint:gosec // G201: the names come from a fixed list
			query = fmt.Sprintf(`DELETE FROM %s WHERE %s = ?`, c.table, c.column)
			if _, err := tx.Exec(query, path); err != nil {
				return fmt.Errorf("failed to clear %s: %w", c.table, err)
			}
		}
		for _, source := range cleared {
			if _, err := trace.Record(tx, by, trace.Entry{
				Path: path, Action: trace.ActionCleared, Value: trace.ClearedValue(trace.WhatMarks, trace.WhyPhotoGone), WasSource: source,
			}); err != nil {
				return err
			}
		}
		if earlierReject.Valid {
			// A flag that is left is about a file that has the name now.
			maker, err := restoredMaker(tx, path, trace.ActionFlag, string(FlagReject))
			if err != nil {
				return err
			}
			_, err = tx.Exec(`INSERT OR IGNORE INTO rejected (path, rejected_at, source_id, approved) VALUES (?, ?, ?, ?)`,
				path, time.Unix(0, earlierReject.Int64).UTC(), maker.source, maker.approved)
			if err != nil {
				return fmt.Errorf("failed to restore the reject flag: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to clear the marks of %s: %w", path, err)
	}
	return nil
}
