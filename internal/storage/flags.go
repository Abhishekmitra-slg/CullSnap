package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Flag is what the person decided about a photo while culling.
type Flag string

// The flags of a photo. A photo has exactly one of them.
const (
	FlagPick   Flag = "pick"
	FlagReject Flag = "reject"
	FlagNone   Flag = "none"
)

// SetFlags gives all photos the same flag, or none of them if one fails. Picks
// stay in the selections table and rejects have their own, so one transaction
// writes both and no crash can leave a photo picked and rejected. sessionID is
// the opened folder, which picks are listed by.
func (s *SQLiteStore) SetFlags(paths []string, sessionID string, flag Flag) error {
	if _, err := flagStatements(flag); err != nil {
		return err
	}
	now := time.Now().UTC()
	err := s.inTransaction(func(tx *sql.Tx) error {
		for _, path := range paths {
			if err := setFlag(tx, path, sessionID, flag, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to save flags: %w", err)
	}
	return nil
}

// flagStatements returns what has to run for one photo to get the flag.
func flagStatements(flag Flag) ([]string, error) {
	switch flag {
	case FlagPick:
		return []string{
			`DELETE FROM rejected WHERE path = ?1`,
			`INSERT OR REPLACE INTO selections (path, session_id, selected_at) VALUES (?1, ?2, ?3)`,
		}, nil
	case FlagReject:
		return []string{
			`DELETE FROM selections WHERE path = ?1`,
			`INSERT OR REPLACE INTO rejected (path, rejected_at) VALUES (?1, ?3)`,
		}, nil
	case FlagNone:
		return []string{
			`DELETE FROM selections WHERE path = ?1`,
			`DELETE FROM rejected WHERE path = ?1`,
		}, nil
	default:
		return nil, fmt.Errorf("unknown flag %q", flag)
	}
}

func setFlag(tx *sql.Tx, path, sessionID string, flag Flag, now time.Time) error {
	statements, err := flagStatements(flag)
	if err != nil {
		return err
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement, path, sessionID, now); err != nil {
			return fmt.Errorf("failed to flag %s: %w", path, err)
		}
	}
	return nil
}

// SaveRatings gives all photos the same star rating (0-5), or none of them if one
// fails. 0 removes the rating.
func (s *SQLiteStore) SaveRatings(paths []string, rating int) error {
	now := time.Now().UTC()
	err := s.inTransaction(func(tx *sql.Tx) error {
		for _, path := range paths {
			if err := setRating(tx, path, rating, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to save ratings: %w", err)
	}
	return nil
}

func setRating(tx *sql.Tx, path string, rating int, now time.Time) error {
	statement := `INSERT OR REPLACE INTO ratings (path, rating, updated_at) VALUES (?1, ?2, ?3)`
	if rating <= 0 {
		statement = `DELETE FROM ratings WHERE path = ?1`
	}
	if _, err := tx.Exec(statement, path, rating, now); err != nil {
		return fmt.Errorf("failed to rate %s: %w", path, err)
	}
	return nil
}

// GetRejectedInDirectory returns the rejected photos below dirPath, sorted. A
// photo that an older version picked afterwards counts as picked, because that
// never moves a file.
func (s *SQLiteStore) GetRejectedInDirectory(dirPath string) (paths []string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Not LIKE, which treats _ as a wildcard and ignores case: rejected photos get
	// moved, so a folder with a similar name must not match.
	prefix := strings.TrimSuffix(dirLikePattern(dirPath), "%")
	rows, err := s.db.Query(`SELECT path FROM rejected
		WHERE substr(path, 1, length(?1)) = ?1
		AND path NOT IN (SELECT path FROM selections WHERE path IS NOT NULL)
		ORDER BY path`, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to query rejected photos: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close rejected photos query: %w", closeErr)
		}
	}()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("failed to read rejected photo: %w", err)
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read rejected photos: %w", err)
	}
	return paths, nil
}

// FlagsOf returns the flag of each path. A photo that an older version picked
// after it was rejected counts as picked.
func (s *SQLiteStore) FlagsOf(paths []string) (map[string]Flag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	flags := make(map[string]Flag, len(paths))
	for _, path := range paths {
		var picked, rejected bool
		err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM selections WHERE path = ?1),
			EXISTS(SELECT 1 FROM rejected WHERE path = ?1)`, path).Scan(&picked, &rejected)
		if err != nil {
			return nil, fmt.Errorf("failed to read the flag of %s: %w", path, err)
		}
		flags[path] = flagFor(picked, rejected)
	}
	return flags, nil
}

// flagFor is the flag of a photo that is in these tables. A pick wins, because an
// older version could pick a rejected photo without taking the reject away.
func flagFor(picked, rejected bool) Flag {
	switch {
	case picked:
		return FlagPick
	case rejected:
		return FlagReject
	default:
		return FlagNone
	}
}

// inTransaction runs change in one transaction under the write lock.
func (s *SQLiteStore) inTransaction(change func(tx *sql.Tx) error) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("failed to roll back: %w", rollbackErr))
		}
	}()
	if err := change(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}
	return nil
}
