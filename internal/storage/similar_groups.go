package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"fmt"
)

// SimilarFile is one photo file of a group of similar shots. Its size and date are
// those the search saw, so that a file that has changed since is not taken for it.
type SimilarFile struct {
	Group    int
	Path     string
	Keep     bool   // the person's or the search's choice of a photo that stays
	Reason   string // why the search would keep it, empty for the others
	Chosen   bool   // the person has said which photos of the group stay
	Size     int64
	Modified int64 // nanoseconds since 1970
}

// ReplaceSimilarGroups stores what a search of folder found, in place of what the
// search before it found.
func (s *SQLiteStore) ReplaceSimilarGroups(folder string, files []SimilarFile) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM similar_groups WHERE folder_path = ?`, folder); err != nil {
			return err
		}
		for _, f := range files {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO similar_groups
				(folder_path, group_no, photo_path, keep, file_size, file_modified, reason)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, folder, f.Group, f.Path, f.Keep, f.Size, f.Modified, f.Reason); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to save the groups of similar shots: %w", err)
	}
	return nil
}

// SimilarFiles returns the stored groups of folder, group by group, the files of
// each in the order in which they were stored.
func (s *SQLiteStore) SimilarFiles(folder string) (files []SimilarFile, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT group_no, photo_path, keep, file_size, file_modified, reason, chosen
		FROM similar_groups WHERE folder_path = ? ORDER BY group_no, rowid`, folder)
	if err != nil {
		return nil, fmt.Errorf("failed to read the groups of similar shots: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to read the groups of similar shots: %w", closeErr)
		}
	}()
	for rows.Next() {
		var f SimilarFile
		if err := rows.Scan(&f.Group, &f.Path, &f.Keep, &f.Size, &f.Modified, &f.Reason, &f.Chosen); err != nil {
			return nil, fmt.Errorf("failed to read the groups of similar shots: %w", err)
		}
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the groups of similar shots: %w", err)
	}
	return files, nil
}

// SetSimilarKeep records for files of the groups of folder whether they stay,
// as the person's choice.
func (s *SQLiteStore) SetSimilarKeep(by trace.By, folder string, keep map[string]bool) error {
	err := s.record(by, func(tx *sql.Tx) error {
		var entries []trace.Entry
		for path, stays := range keep {
			var was bool
			found, err := optionalRow(tx.QueryRow(`SELECT keep FROM similar_groups WHERE folder_path = ? AND photo_path = ?`,
				folder, path), &was)
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			if _, err := tx.Exec(`UPDATE similar_groups SET keep = ?, chosen = 1 WHERE folder_path = ? AND photo_path = ?`,
				stays, folder, path); err != nil {
				return err
			}
			if was != stays {
				entries = append(entries, trace.Entry{Path: path, Action: trace.ActionKeep, Value: keepValue(stays), Was: keepValue(was)})
			}
		}
		_, err := trace.Record(tx, by, entries...)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to save which photos stay: %w", err)
	}
	return nil
}

// forgetSimilarGroups drops the stored groups of exactly this folder, before the
// paths of another one are rewritten to it: two groups with one number would
// become one. A search brings them back.
func forgetSimilarGroups(tx *sql.Tx, folder string) error {
	if _, err := tx.Exec(`DELETE FROM similar_groups WHERE folder_path = ?`, folder); err != nil {
		return fmt.Errorf("failed to forget the groups of similar shots: %w", err)
	}
	return nil
}

func keepValue(stays bool) string {
	if stays {
		return "stays"
	}
	return "goes"
}
