package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// errNotThePerson refuses to apply a suggestion for anyone else: a mark that is
// recorded as agreed to by the person has to come from them.
var errNotThePerson = errors.New("only the person can apply a suggestion")

// MarkChange sets the flag, the stars or both of one file, if they are still what
// the window last saved. Undo and redo use it: a mark made meanwhile, for
// example stars taken from an .xmp file, must not be overwritten by an old one.
// The two switches keep an undo of a pick from touching stars, and the other way
// round.
type MarkChange struct {
	Path      string `json:"path"`
	SetFlag   bool   `json:"setFlag"`
	FlagFrom  string `json:"flagFrom"`
	FlagTo    string `json:"flagTo"`
	SetStars  bool   `json:"setStars"`
	StarsFrom int    `json:"starsFrom"`
	StarsTo   int    `json:"starsTo"`
	// Proposal is the run whose suggestion the person applies with this change.
	Proposal int64 `json:"proposal,omitempty"`
}

func (c *MarkChange) check() error {
	if c.SetFlag {
		if _, err := flagStatements(Flag(c.FlagTo)); err != nil {
			return err
		}
		if _, err := flagStatements(Flag(c.FlagFrom)); err != nil {
			return err
		}
	}
	if c.SetStars && (c.StarsFrom < 0 || c.StarsFrom > 5 || c.StarsTo < 0 || c.StarsTo > 5) {
		return fmt.Errorf("rating must be between 0 and 5")
	}
	return nil
}

// ChangeMarks applies the changes in one transaction and returns the paths it
// left out because they no longer were what the change expects. One bad value or
// failed write changes nothing. sessionID is the opened folder, which picks are
// listed by.
func (s *SQLiteStore) ChangeMarks(by trace.By, sessionID string, changes []MarkChange) (left []string, err error) {
	// Checked before anything is written, so that a bad value changes nothing.
	for i := range changes {
		if err := changes[i].check(); err != nil {
			return nil, fmt.Errorf("failed to change the marks of %s: %w", changes[i].Path, err)
		}
	}
	now := time.Now().UTC()
	err = s.record(by, func(tx *sql.Tx) error {
		if slices.ContainsFunc(changes, func(c MarkChange) bool { return c.Proposal != 0 }) {
			person, err := trace.IsPerson(tx, by)
			if err != nil {
				return err
			}
			if !person {
				return errNotThePerson
			}
		}
		for i := range changes {
			change := &changes[i]
			unchanged, err := stillAsExpected(tx, change)
			if err != nil {
				return err
			}
			if !unchanged {
				left = append(left, change.Path)
				continue
			}
			if change.Proposal != 0 {
				if err := applySuggested(tx, by, change, sessionID, now); err != nil {
					return err
				}
				continue
			}
			if change.SetFlag {
				if err := restoreFlag(tx, by, change.Path, sessionID, Flag(change.FlagTo), now); err != nil {
					return err
				}
			}
			if change.SetStars {
				if err := restoreRating(tx, by, change.Path, change.StarsTo, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to change marks: %w", err)
	}
	return left, nil
}

// stillAsExpected reports whether the parts that the change sets still have the
// values it starts from.
func stillAsExpected(tx *sql.Tx, change *MarkChange) (bool, error) {
	if change.SetFlag {
		var picked, rejected bool
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM selections WHERE path = ?1),
			EXISTS(SELECT 1 FROM rejected WHERE path = ?1)`, change.Path).Scan(&picked, &rejected)
		if err != nil {
			return false, fmt.Errorf("failed to read the flag of %s: %w", change.Path, err)
		}
		if flagFor(picked, rejected) != Flag(change.FlagFrom) {
			return false, nil
		}
	}
	if change.SetStars {
		var stars int
		err := tx.QueryRow(`SELECT COALESCE((SELECT rating FROM ratings WHERE path = ?1), 0)`, change.Path).Scan(&stars)
		if err != nil {
			return false, fmt.Errorf("failed to read the rating of %s: %w", change.Path, err)
		}
		if stars != change.StarsFrom {
			return false, nil
		}
	}
	return true, nil
}

// restoredMaker is who a mark that is given back was by. Without it, undoing and
// redoing the marks of an assistant would turn them into the person's. Where the
// history does not say, as after the record was cleared, nobody is named: it may
// have been anyone.
func restoredMaker(tx *sql.Tx, path string, action trace.Action, value string) (markMaker, error) {
	source, approved, _, err := trace.MakerOf(tx, path, action, value)
	if err != nil {
		return markMaker{}, err
	}
	return markMaker{source: source, approved: approved}, nil
}

// restoreFlag is setFlag for undo and redo.
func restoreFlag(tx *sql.Tx, by trace.By, path, sessionID string, flag Flag, now time.Time) error {
	was, maker, err := currentFlag(tx, path)
	if err != nil {
		return err
	}
	if was != flag {
		restored := markMaker{}
		if flag != FlagNone {
			if restored, err = restoredMaker(tx, path, trace.ActionFlag, string(flag)); err != nil {
				return err
			}
		}
		if _, err := trace.Record(tx, by, trace.Entry{
			Path: path, Action: trace.ActionFlag, Value: string(flag), Was: string(was), WasSource: maker.source, WasApproved: maker.approved,
		}); err != nil {
			return err
		}
		maker = restored
	}
	return writeFlag(tx, path, sessionID, flag, maker, now)
}

// restoreRating is setRating for undo and redo.
func restoreRating(tx *sql.Tx, by trace.By, path string, stars int, now time.Time) error {
	was, maker, err := currentRating(tx, path)
	if err != nil {
		return err
	}
	if was != stars {
		restored := markMaker{}
		if stars > 0 {
			if restored, err = restoredMaker(tx, path, trace.ActionStars, strconv.Itoa(stars)); err != nil {
				return err
			}
		}
		if _, err := trace.Record(tx, by, starsEntry(path, was, stars, maker)); err != nil {
			return err
		}
		maker = restored
	}
	return writeRating(tx, path, stars, maker, now)
}
