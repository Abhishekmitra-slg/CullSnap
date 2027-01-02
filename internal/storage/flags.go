package storage

import (
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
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
func (s *SQLiteStore) SetFlags(by trace.By, paths []string, sessionID string, flag Flag) error {
	if _, err := flagStatements(flag); err != nil {
		return err
	}
	now := time.Now().UTC()
	err := s.record(by, func(tx *sql.Tx) error {
		// The lines are written together, which prepares their statement once.
		var lines []trace.Entry
		for _, path := range paths {
			if err := setFlag(tx, by, &lines, path, sessionID, flag, now); err != nil {
				return err
			}
		}
		_, err := trace.Record(tx, by, lines...)
		return err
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
			`INSERT OR REPLACE INTO selections (path, session_id, selected_at, source_id, approved) VALUES (?1, ?2, ?3, ?4, ?5)`,
		}, nil
	case FlagReject:
		return []string{
			`DELETE FROM selections WHERE path = ?1`,
			`INSERT OR REPLACE INTO rejected (path, rejected_at, source_id, approved) VALUES (?1, ?3, ?4, ?5)`,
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

// markMaker is who a mark is by: the source that proposed its value, and
// whether the person applied that proposal.
type markMaker struct {
	source   int64
	approved bool
}

// currentFlag returns the flag of a photo and who made it.
func currentFlag(tx *sql.Tx, path string) (Flag, markMaker, error) {
	var picked, rejected markMaker
	isPicked, err := optionalRow(tx.QueryRow(`SELECT source_id, approved FROM selections WHERE path = ?`, path),
		&picked.source, &picked.approved)
	if err != nil {
		return "", markMaker{}, fmt.Errorf("failed to read the flag of %s: %w", path, err)
	}
	isRejected, err := optionalRow(tx.QueryRow(`SELECT source_id, approved FROM rejected WHERE path = ?`, path),
		&rejected.source, &rejected.approved)
	if err != nil {
		return "", markMaker{}, fmt.Errorf("failed to read the flag of %s: %w", path, err)
	}
	switch flag := flagFor(isPicked, isRejected); flag {
	case FlagPick:
		return flag, picked, nil
	case FlagReject:
		return flag, rejected, nil
	default:
		return flag, markMaker{}, nil
	}
}

// setFlag gives a photo a flag and adds the line for it to lines, which the
// caller records in the same transaction.
func setFlag(tx *sql.Tx, by trace.By, lines *[]trace.Entry, path, sessionID string, flag Flag, now time.Time) error {
	was, maker, err := currentFlag(tx, path)
	if err != nil {
		return err
	}
	// Setting what is there already changes nothing about who made it.
	if was != flag {
		*lines = append(*lines, trace.Entry{
			Path: path, Action: trace.ActionFlag, Value: string(flag), Was: string(was), WasSource: maker.source, WasApproved: maker.approved,
		})
		maker = markMaker{source: by.Source()}
	}
	return writeFlag(tx, path, sessionID, flag, maker, now)
}

// writeFlag stores a flag with its maker. Only a method that also writes the
// line of history may call it.
func writeFlag(tx *sql.Tx, path, sessionID string, flag Flag, maker markMaker, now time.Time) error {
	if err := unaccept(tx, path); err != nil {
		return err
	}
	statements, err := flagStatements(flag)
	if err != nil {
		return err
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement, path, sessionID, now, maker.source, maker.approved); err != nil {
			return fmt.Errorf("failed to flag %s: %w", path, err)
		}
	}
	return nil
}

// unaccept takes back what the person accepted in a review for a file whose
// marks are written again: the yes was given about the marks it had then, and
// must not overwrite newer ones.
func unaccept(tx *sql.Tx, path string) error {
	if _, err := tx.Exec(`UPDATE agent_suggestions SET choice = ? WHERE path = ? AND state = ? AND choice = ?`,
		suggest.ChoiceNone, path, suggest.Open, suggest.ChoiceAccepted); err != nil {
		return fmt.Errorf("failed to take back what was accepted for %s: %w", path, err)
	}
	return nil
}

// SaveRatings gives all photos the same star rating (0-5), or none of them if one
// fails. 0 removes the rating.
func (s *SQLiteStore) SaveRatings(by trace.By, paths []string, rating int) error {
	now := time.Now().UTC()
	err := s.record(by, func(tx *sql.Tx) error {
		var lines []trace.Entry
		for _, path := range paths {
			if err := setRating(tx, by, &lines, path, rating, now); err != nil {
				return err
			}
		}
		_, err := trace.Record(tx, by, lines...)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to save ratings: %w", err)
	}
	return nil
}

// currentRating returns the stars of a photo, 0 for none, and who gave them.
func currentRating(tx *sql.Tx, path string) (stars int, maker markMaker, err error) {
	if _, err := optionalRow(tx.QueryRow(`SELECT rating, source_id, approved FROM ratings WHERE path = ?`, path),
		&stars, &maker.source, &maker.approved); err != nil {
		return 0, markMaker{}, fmt.Errorf("failed to read the rating of %s: %w", path, err)
	}
	return stars, maker, nil
}

func setRating(tx *sql.Tx, by trace.By, lines *[]trace.Entry, path string, rating int, now time.Time) error {
	was, maker, err := currentRating(tx, path)
	if err != nil {
		return err
	}
	rating = max(rating, 0)
	if was != rating {
		*lines = append(*lines, starsEntry(path, was, rating, maker))
		maker = markMaker{source: by.Source()}
	}
	return writeRating(tx, path, rating, maker, now)
}

func starsEntry(path string, was, stars int, maker markMaker) trace.Entry {
	return trace.Entry{
		Path: path, Action: trace.ActionStars, Value: strconv.Itoa(stars), Was: strconv.Itoa(was),
		WasSource: maker.source, WasApproved: maker.approved,
	}
}

// writeRating stores stars with their maker. Only a method that also writes the
// line of history may call it.
func writeRating(tx *sql.Tx, path string, rating int, maker markMaker, now time.Time) error {
	if err := unaccept(tx, path); err != nil {
		return err
	}
	var err error
	if rating <= 0 {
		_, err = tx.Exec(`DELETE FROM ratings WHERE path = ?`, path)
	} else {
		_, err = tx.Exec(`INSERT OR REPLACE INTO ratings (path, rating, updated_at, source_id, approved) VALUES (?, ?, ?, ?, ?)`,
			path, rating, now, maker.source, maker.approved)
	}
	if err != nil {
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
