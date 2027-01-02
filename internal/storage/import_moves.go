package storage

import (
	"context"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
)

var _ imports.Journal = (*SQLiteStore)(nil)

// movedPathColumns are all columns that hold the path of a file or folder which
// can be in a device folder, but for those of the record of who did what, which
// internal/trace moves: Uses and Mentions must not count old history as use.
var movedPathColumns = []struct{ table, column string }{
	{"selections", "path"},
	{"selections", "session_id"},
	{"recents", "path"},
	{"recent_shoots", "path"},
	{"recent_shoots", "cover_path"},
	{"exported", "path"},
	{"ratings", "path"},
	{"rejected", "path"},
	{"rating_sidecars", "photo_path"},
	{"rating_sidecars", "sidecar_path"},
	{"ai_scores", "photo_path"},
	{"photo_info", "photo_path"},
	{"similar_groups", "folder_path"},
	{"similar_groups", "photo_path"},
	{"scoring_plugins", "photo_path"},
	{"face_clusters", "folder_path"},
	{"face_clusters", "representative_path"},
	{"face_merges", "folder_path"},
	{"face_merges", "representative_path"},
	{"face_detections", "photo_path"},
	{"vlm_scores", "folder_path"},
	{"vlm_scores", "photo_path"},
	{"vlm_rankings", "folder_path"},
	{"vlm_rankings", "photo_path"},
	{"vlm_ranking_groups", "folder_path"},
	{"vlm_token_usage", "folder_path"},
	{"duplicate_moves", "folder_path"},
	{"duplicate_moves", "original_path"},
	{"duplicate_moves", "moved_path"},
	{"duplicate_moves", "restore_path"},
	{"agent_suggestions", "path"},
}

// durable runs change in a transaction that survives a power failure once it has
// returned. The database otherwise runs with synchronous=NORMAL, where the last
// commits can be lost, and files are deleted on the strength of these.
func (s *SQLiteStore) durable(change func(tx *sql.Tx) error) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to get a database connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, sql.ErrConnDone) && logger.Log != nil {
			logger.Log.Debug("storage: failed to release connection", "error", closeErr)
		}
	}()

	pragmas := []struct {
		name, value string
		previous    int
	}{{name: "synchronous", value: "FULL"}, {name: "fullfsync", value: "1"}}
	changed := 0
	defer func() {
		for _, p := range pragmas[:changed] {
			if _, restoreErr := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA %s = %d", p.name, p.previous)); restoreErr != nil {
				if logger.Log != nil {
					logger.Log.Warn("storage: discarding connection", "pragma", p.name, "error", restoreErr)
				}
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				return
			}
		}
	}()
	for i := range pragmas {
		p := &pragmas[i]
		if err := conn.QueryRowContext(ctx, "PRAGMA "+p.name).Scan(&p.previous); err != nil {
			return fmt.Errorf("failed to read pragma %s: %w", p.name, err)
		}
		if _, err := conn.ExecContext(ctx, "PRAGMA "+p.name+" = "+p.value); err != nil {
			return fmt.Errorf("failed to set pragma %s: %w", p.name, err)
		}
		changed++
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after Commit
	if err := change(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}
	return nil
}

// changeOne runs a statement that has to change exactly one row.
func changeOne(tx *sql.Tx, query string, args ...any) error {
	res, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("the move is not in the expected state (%d rows)", n)
	}
	return nil
}

// Pending returns the moves that are not finished.
func (s *SQLiteStore) Pending() (moves []imports.Move, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT id, state, source_dir, target_dir FROM import_moves ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("failed to query import moves: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m imports.Move
		if err := rows.Scan(&m.ID, &m.State, &m.SourceDir, &m.TargetDir); err != nil {
			return nil, fmt.Errorf("failed to read import move: %w", err)
		}
		moves = append(moves, m)
	}
	return moves, rows.Err()
}

// Plan stores a new move.
func (s *SQLiteStore) Plan(sourceDir, targetDir string) (id int64, err error) {
	err = s.durable(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO import_moves (state, source_dir, target_dir) VALUES (?, ?, ?)`,
			imports.StatePlanned, sourceDir, targetDir)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("failed to plan import move: %w", err)
	}
	return id, nil
}

// Retarget changes where a folder goes, before it gets there.
func (s *SQLiteStore) Retarget(id int64, targetDir string) error {
	err := s.durable(func(tx *sql.Tx) error {
		return changeOne(tx, `UPDATE import_moves SET target_dir = ? WHERE id = ? AND state <> ?`, targetDir, id, imports.StateRecorded)
	})
	if err != nil {
		return fmt.Errorf("failed to retarget import move: %w", err)
	}
	return nil
}

// MarkCopied records that a verified copy exists.
func (s *SQLiteStore) MarkCopied(id int64) error {
	return s.setImportMoveState(id, imports.StatePlanned, imports.StateCopied)
}

// MarkPlanned records that the copy is gone again.
func (s *SQLiteStore) MarkPlanned(id int64) error {
	return s.setImportMoveState(id, imports.StateCopied, imports.StatePlanned)
}

func (s *SQLiteStore) setImportMoveState(id int64, from, to imports.State) error {
	err := s.durable(func(tx *sql.Tx) error {
		return changeOne(tx, `UPDATE import_moves SET state = ? WHERE id = ? AND state = ?`, to, id, from)
	})
	if err != nil {
		return fmt.Errorf("failed to mark import move %s: %w", to, err)
	}
	return nil
}

// Commit points the stored paths of a folder at its new place.
func (s *SQLiteStore) Commit(id int64) error {
	err := s.durable(func(tx *sql.Tx) error {
		var source, target string
		if err := tx.QueryRow(`SELECT source_dir, target_dir FROM import_moves WHERE id = ?`, id).Scan(&source, &target); err != nil {
			return err
		}
		if !filepath.IsAbs(source) || !filepath.IsAbs(target) || source == target {
			return fmt.Errorf("cannot move the paths of %q to %q", source, target)
		}
		if err := changeOne(tx, `UPDATE import_moves SET state = ? WHERE id = ? AND state <> ?`,
			imports.StateRecorded, id, imports.StateRecorded); err != nil {
			return err
		}
		if err := forgetSimilarGroups(tx, target); err != nil {
			return err
		}
		for _, c := range movedPathColumns {
			// Not LIKE, which treats _ as a wildcard and ignores case. The table
			// and column names come from the list above.
			//nolint:gosec // G201: the names come from a fixed list
			query := fmt.Sprintf(`UPDATE OR REPLACE %[1]s SET %[2]s = ?2 || substr(%[2]s, length(?1)+1)
				WHERE %[2]s = ?1 OR substr(%[2]s, 1, length(?1)+1) = ?1 || ?3`, c.table, c.column)
			if _, err := tx.Exec(query, source, target, string(filepath.Separator)); err != nil {
				return fmt.Errorf("rewrite %s.%s: %w", c.table, c.column, err)
			}
		}
		return trace.MoveFolder(tx, source, target)
	})
	if err != nil {
		return fmt.Errorf("failed to commit import move: %w", err)
	}
	return nil
}

// Finish forgets a move.
func (s *SQLiteStore) Finish(id int64) error {
	err := s.durable(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM import_moves WHERE id = ?`, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to finish import move: %w", err)
	}
	return nil
}

// Mentions reports whether a stored path is exactly folder.
func (s *SQLiteStore) Mentions(folder string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range movedPathColumns {
		var found bool
		query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE %s = ?)`, c.table, c.column) //nolint:gosec // fixed list
		if err := s.db.QueryRow(query, folder).Scan(&found); err != nil {
			return false, fmt.Errorf("failed to search %s.%s: %w", c.table, c.column, err)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// Uses reports whether a stored path is folder or below it.
func (s *SQLiteStore) Uses(folder string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range movedPathColumns {
		var found bool
		query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %[1]s WHERE %[2]s = ?1 OR substr(%[2]s, 1, length(?2)) = ?2)`, c.table, c.column) //nolint:gosec // fixed list
		if err := s.db.QueryRow(query, folder, folder+string(filepath.Separator)).Scan(&found); err != nil {
			return false, fmt.Errorf("failed to search %s.%s: %w", c.table, c.column, err)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// ReplaceFolder changes the stored paths that are exactly oldDir to newDir.
func (s *SQLiteStore) ReplaceFolder(oldDir, newDir string) error {
	err := s.durable(func(tx *sql.Tx) error {
		// Both folders number their groups from the start, so they can't be joined.
		for _, dir := range []string{oldDir, newDir} {
			if err := forgetSimilarGroups(tx, dir); err != nil {
				return err
			}
		}
		for _, c := range movedPathColumns {
			query := fmt.Sprintf(`UPDATE OR REPLACE %s SET %s = ? WHERE %s = ?`, c.table, c.column, c.column) //nolint:gosec // fixed list
			if _, err := tx.Exec(query, newDir, oldDir); err != nil {
				return fmt.Errorf("rewrite %s.%s: %w", c.table, c.column, err)
			}
		}
		return trace.ReplaceRunFolder(tx, oldDir, newDir)
	})
	if err != nil {
		return fmt.Errorf("failed to replace folder: %w", err)
	}
	return nil
}

// DuplicateMovesBelow returns the moves by Find Duplicates that name a file
// below dir.
func (s *SQLiteStore) DuplicateMovesBelow(dir string) (moves []DuplicateMove, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	prefix := dir + string(filepath.Separator)
	rows, err := s.db.Query(
		`SELECT id, original_path, moved_path, size, restore_path FROM duplicate_moves
		 WHERE substr(original_path, 1, length(?1)) = ?1
		    OR substr(moved_path, 1, length(?1)) = ?1
		    OR substr(restore_path, 1, length(?1)) = ?1`, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to query duplicate moves: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m DuplicateMove
		if err := rows.Scan(&m.ID, &m.OriginalPath, &m.MovedPath, &m.Size, &m.RestorePath); err != nil {
			return nil, fmt.Errorf("failed to read duplicate move: %w", err)
		}
		moves = append(moves, m)
	}
	return moves, rows.Err()
}
