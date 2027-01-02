package storage

import (
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"database/sql"
	"fmt"
	"time"
)

// hasMark reports whether a file has a flag or stars, by whomever.
func hasMark(tx *sql.Tx, path string) (bool, error) {
	flag, _, err := currentFlag(tx, path)
	if err != nil {
		return false, err
	}
	stars, _, err := currentRating(tx, path)
	if err != nil {
		return false, err
	}
	return flag != FlagNone || stars != 0, nil
}

// markedBefore reports whether the maker of a run has marked a file itself, in
// this run or an earlier one.
func markedBefore(tx *sql.Tx, by trace.By, path string) (bool, error) {
	var was bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM agent_suggestions g JOIN ai_runs r ON r.id = g.run_id
		JOIN ai_sources s ON s.id = r.source_id WHERE g.path = ? AND g.state IN (?, ?)
		AND (s.kind, s.ref) = (SELECT kind, ref FROM ai_sources WHERE id = ?))`,
		path, suggest.Marked, suggest.TakenBack, by.Source()).Scan(&was); err != nil {
		return false, fmt.Errorf("failed to read what was marked before: %w", err)
	}
	return was, nil
}

// markDirectly writes the marks of a file that had none, as marks of the run
// that the person did not apply, and keeps what taking them back needs. The
// folder is the session that the window files its marks under.
func markDirectly(tx *sql.Tx, by trace.By, folder string, mark *suggest.Mark, now time.Time) (suggest.Change, error) {
	change := suggest.Change{Path: mark.Path, FlagFrom: string(FlagNone), FlagTo: string(FlagNone)}
	change.SetFlag = mark.Flag != "" && Flag(mark.Flag) != FlagNone
	change.SetStars = mark.Stars > 0
	if mark.Stars > 5 {
		return change, fmt.Errorf("rating must be between 0 and 5")
	}
	maker := markMaker{source: by.Source()}
	var lines []trace.Entry
	if change.SetFlag {
		if _, err := flagStatements(Flag(mark.Flag)); err != nil {
			return change, err
		}
		change.FlagTo = mark.Flag
		lines = append(lines, trace.Entry{Path: mark.Path, Action: trace.ActionFlag, Value: mark.Flag, Was: string(FlagNone)})
		if err := writeFlag(tx, mark.Path, folder, Flag(mark.Flag), maker, now); err != nil {
			return change, err
		}
	}
	if change.SetStars {
		change.StarsTo = mark.Stars
		lines = append(lines, starsEntry(mark.Path, 0, mark.Stars, markMaker{}))
		if err := writeRating(tx, mark.Path, mark.Stars, maker, now); err != nil {
			return change, err
		}
	}
	ids, err := trace.Record(tx, by, lines...)
	if err != nil {
		return change, err
	}
	// The older suggestions of this maker about the file give way.
	if _, err := tx.Exec(`UPDATE agent_suggestions SET state = ? WHERE path = ? AND state = ? AND run_id <> ? AND run_id IN
		(SELECT r.id FROM ai_runs r JOIN ai_sources s ON s.id = r.source_id
		 WHERE (s.kind, s.ref) = (SELECT kind, ref FROM ai_sources WHERE id = ?))`,
		suggest.Replaced, mark.Path, suggest.Open, by.Run(), by.Source()); err != nil {
		return change, fmt.Errorf("failed to replace older suggestions: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO agent_suggestions
		(run_id, path, at, history_id, set_flag, flag_from, flag_to, set_stars, stars_from, stars_to, file_size, file_modified, reason, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`,
		by.Run(), mark.Path, now.Unix(), ids[0], change.SetFlag, change.FlagFrom, change.FlagTo, change.SetStars, change.StarsTo,
		mark.Size, mark.Modified, mark.Reason, suggest.Marked); err != nil {
		return change, fmt.Errorf("failed to keep what was marked: %w", err)
	}
	return change, nil
}

// TakeBackMarks takes away the marks that the given runs set themselves, where
// they are still as the run left them: a mark that the person or anyone else has
// touched since stays. With paths, only those files.
func (s *SQLiteStore) TakeBackMarks(by trace.By, runs []int64, paths []string) (changes []suggest.Change, err error) {
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		wanted[path] = true
	}
	now := time.Now()
	err = s.record(by, func(tx *sql.Tx) error {
		for _, run := range runs {
			var source int64
			if err := tx.QueryRow(`SELECT source_id FROM ai_runs WHERE id = ?`, run).Scan(&source); err != nil {
				return fmt.Errorf("failed to read who did run %d: %w", run, err)
			}
			marked, err := suggestionPaths(tx, `SELECT path FROM agent_suggestions WHERE run_id = ? AND state = ?`, run, suggest.Marked)
			if err != nil {
				return err
			}
			for _, path := range marked {
				if len(paths) > 0 && !wanted[path] {
					continue
				}
				change, err := takeBack(tx, by, run, source, path, now)
				if err != nil {
					return err
				}
				if change.SetFlag || change.SetStars {
					changes = append(changes, change)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to take back marks: %w", err)
	}
	return changes, nil
}

func takeBack(tx *sql.Tx, by trace.By, run, source int64, path string, now time.Time) (suggest.Change, error) {
	change := suggest.Change{Path: path, FlagFrom: string(FlagNone), FlagTo: string(FlagNone)}
	var setFlag, setStars bool
	var flagTo, session string
	var starsTo int
	if err := tx.QueryRow(`SELECT g.set_flag, g.flag_to, g.set_stars, g.stars_to, r.dir FROM agent_suggestions g
		JOIN ai_runs r ON r.id = g.run_id WHERE g.run_id = ? AND g.path = ?`, run, path).
		Scan(&setFlag, &flagTo, &setStars, &starsTo, &session); err != nil {
		return change, fmt.Errorf("failed to read what was marked: %w", err)
	}
	asLeft := markMaker{source: source}
	var lines []trace.Entry
	if setFlag {
		flag, maker, err := currentFlag(tx, path)
		if err != nil {
			return change, err
		}
		if flag == Flag(flagTo) && maker == asLeft {
			change.SetFlag, change.FlagFrom = true, flagTo
			lines = append(lines, trace.Entry{Path: path, Action: trace.ActionFlag, Value: string(FlagNone), Was: flagTo, WasSource: source})
			if err := writeFlag(tx, path, session, FlagNone, markMaker{}, now); err != nil {
				return change, err
			}
		}
	}
	if setStars {
		stars, maker, err := currentRating(tx, path)
		if err != nil {
			return change, err
		}
		if stars == starsTo && maker == asLeft {
			change.SetStars, change.StarsFrom = true, starsTo
			lines = append(lines, starsEntry(path, starsTo, 0, maker))
			if err := writeRating(tx, path, 0, markMaker{}, now); err != nil {
				return change, err
			}
		}
	}
	if _, err := trace.Record(tx, by, lines...); err != nil {
		return change, err
	}
	// Also where nothing was taken: the mark is no longer the run's to take.
	if _, err := tx.Exec(`UPDATE agent_suggestions SET state = ? WHERE run_id = ? AND path = ?`,
		suggest.TakenBack, run, path); err != nil {
		return change, fmt.Errorf("failed to keep that a mark was taken back: %w", err)
	}
	return change, nil
}
