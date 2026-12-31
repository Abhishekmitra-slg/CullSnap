package storage

import (
	"errors"
	"fmt"
)

// ShootSummary is what a folder held when it was last read.
type ShootSummary struct {
	Photos int
	// FirstTaken is the date of its oldest file, in Unix nanoseconds, or 0.
	FirstTaken int64
	// CoverPath is the file that stands for the folder, and CoverModified its
	// date in Unix nanoseconds, which the name of its thumbnail depends on.
	CoverPath     string
	CoverModified int64
}

// SaveShootSummary records what a folder holds. A folder that is not on the list
// of recent folders is left out, so that the table cannot outgrow that list.
func (s *SQLiteStore) SaveShootSummary(dir string, summary ShootSummary) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.db.Exec(`INSERT OR REPLACE INTO recent_shoots
		(path, photo_count, first_taken, cover_path, cover_modified)
		SELECT ?1, ?2, ?3, ?4, ?5 WHERE EXISTS (SELECT 1 FROM recents WHERE path = ?1)`,
		dir, summary.Photos, summary.FirstTaken, summary.CoverPath, summary.CoverModified); err != nil {
		return fmt.Errorf("failed to save the summary of %s: %w", dir, err)
	}
	// Folders that have dropped off the list of recent folders are forgotten.
	if _, err := s.db.Exec("DELETE FROM recent_shoots WHERE path NOT IN (SELECT path FROM recents)"); err != nil {
		return fmt.Errorf("failed to tidy the folder summaries: %w", err)
	}
	return nil
}

// GetShootSummaries returns the recorded summaries by folder path.
func (s *SQLiteStore) GetShootSummaries() (summaries map[string]ShootSummary, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query("SELECT path, photo_count, first_taken, cover_path, cover_modified FROM recent_shoots")
	if err != nil {
		return nil, fmt.Errorf("failed to query folder summaries: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	summaries = make(map[string]ShootSummary)
	for rows.Next() {
		var dir string
		var summary ShootSummary
		if err := rows.Scan(&dir, &summary.Photos, &summary.FirstTaken, &summary.CoverPath, &summary.CoverModified); err != nil {
			return nil, fmt.Errorf("failed to read a folder summary: %w", err)
		}
		summaries[dir] = summary
	}
	return summaries, rows.Err()
}
