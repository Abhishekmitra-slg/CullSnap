package storage

import "fmt"

// DuplicateMove is one file moved by Find Duplicates that can still be undone.
type DuplicateMove struct {
	ID           int64
	OriginalPath string
	MovedPath    string
	Size         int64
}

// RecordDuplicateMove stores a move so that it can be undone after a restart.
// Moves that the user confirmed together share a batchID.
func (s *SQLiteStore) RecordDuplicateMove(batchID int64, folderPath, originalPath, movedPath string, size int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.Exec(
		`INSERT INTO duplicate_moves (batch_id, folder_path, original_path, moved_path, size) VALUES (?, ?, ?, ?, ?)`,
		batchID, folderPath, originalPath, movedPath, size,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to record duplicate move: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to read duplicate move id: %w", err)
	}
	return id, nil
}

// DeleteDuplicateMove removes a move that was undone or never happened.
func (s *SQLiteStore) DeleteDuplicateMove(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.db.Exec(`DELETE FROM duplicate_moves WHERE id = ?`, id); err != nil {
		return fmt.Errorf("failed to delete duplicate move: %w", err)
	}
	return nil
}

// GetLastDuplicateMoves returns the most recent batch of moves for a folder,
// newest first, or an empty slice if there is nothing to undo.
func (s *SQLiteStore) GetLastDuplicateMoves(folderPath string) (moves []DuplicateMove, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(
		`SELECT id, original_path, moved_path, size FROM duplicate_moves
		 WHERE folder_path = ? AND batch_id = (
			SELECT batch_id FROM duplicate_moves WHERE folder_path = ? ORDER BY id DESC LIMIT 1
		 ) ORDER BY id DESC`,
		folderPath, folderPath,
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
		if err := rows.Scan(&m.ID, &m.OriginalPath, &m.MovedPath, &m.Size); err != nil {
			return nil, fmt.Errorf("failed to read duplicate move: %w", err)
		}
		moves = append(moves, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read duplicate moves: %w", err)
	}
	return moves, nil
}
