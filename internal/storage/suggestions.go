package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// Open suggestions are dropped after a month, decided ones after three.
	openSuggestionsKept = 30 * 24 * time.Hour
	suggestionsKept     = 90 * 24 * time.Hour
)

// AddSuggestions stores what the run of by suggests about folder, and returns the shots that
// wait for the person and those that are marked so already. Of a file that the
// run named before, the later suggestion counts. A call beyond a limit is
// refused as a whole: a program must not be able to fill the record.
func (s *SQLiteStore) AddSuggestions(by trace.By, folder string, marks []suggest.Mark, limits suggest.Limits) (waiting, unchanged int, err error) {
	stored, err := s.storeSuggestions(by, folder, marks, limits, false)
	return stored.Waiting, stored.Unchanged, err
}

// SuggestAndMark is AddSuggestions for a caller that may mark by itself: a shot
// of which no file has a flag or stars is marked at once, and the rest wait.
func (s *SQLiteStore) SuggestAndMark(by trace.By, folder string, marks []suggest.Mark, limits suggest.Limits) (suggest.Stored, error) {
	return s.storeSuggestions(by, folder, marks, limits, true)
}

func (s *SQLiteStore) storeSuggestions(by trace.By, folder string, marks []suggest.Mark, limits suggest.Limits, direct bool) (stored suggest.Stored, err error) {
	if by.Run() == 0 {
		return stored, errors.New("failed to suggest: only a run can")
	}
	now := time.Now()
	err = s.record(by, func(tx *sql.Tx) error {
		// Asked in the step that writes: a turn can end while a call is on its way.
		running, err := trace.ContinueRun(tx, by, folder)
		if err != nil {
			return err
		}
		if !running {
			return suggest.ErrRunOver
		}
		// Whether a shot has a mark is read before any of its files is written,
		// as the two files of a pair are one photo to the person.
		marked := map[int]bool{}
		if direct {
			for i := range marks {
				has, err := hasMark(tx, marks[i].Path)
				if err != nil {
					return err
				}
				// A photo the caller marked before and that is bare again was
				// cleared by the person, or taken back: that is their decision,
				// so this time it is only suggested.
				was, err := markedBefore(tx, by, marks[i].Path)
				if err != nil {
					return err
				}
				marked[marks[i].Shot] = marked[marks[i].Shot] || has || was
			}
		}
		// 1: a file of the shot waits. 2: one was marked.
		became := map[int]int{}
		files := 0
		for i := range marks {
			mark := &marks[i]
			result := 0
			if direct && !marked[mark.Shot] && (mark.Flag != "" && Flag(mark.Flag) != FlagNone || mark.Stars > 0) {
				change, err := markDirectly(tx, by, folder, mark, now)
				if err != nil {
					return err
				}
				stored.Changes = append(stored.Changes, change)
				result = 2
			} else {
				waits, err := addSuggestion(tx, by, mark, now)
				if err != nil {
					return err
				}
				if waits {
					result = 1
				}
			}
			if result > 0 {
				files++
			}
			became[mark.Shot] = max(became[mark.Shot], result)
		}
		for _, result := range became {
			switch result {
			case 2:
				stored.Marked++
			case 1:
				stored.Waiting++
			default:
				stored.Unchanged++
			}
		}
		return checkSuggestionLimits(tx, by, files, limits, now)
	})
	if err != nil {
		return suggest.Stored{}, fmt.Errorf("failed to store suggestions: %w", err)
	}
	logger.Log.Debug("storage: suggestions", "run", by.Run(), "waiting", stored.Waiting, "marked", stored.Marked, "unchanged", stored.Unchanged)
	return stored, nil
}

// addSuggestion stores one file, and reports whether it differs from the marks
// the file has.
func addSuggestion(tx *sql.Tx, by trace.By, mark *suggest.Mark, now time.Time) (bool, error) {
	flag, _, err := currentFlag(tx, mark.Path)
	if err != nil {
		return false, err
	}
	stars, _, err := currentRating(tx, mark.Path)
	if err != nil {
		return false, err
	}
	setFlag := mark.Flag != "" && Flag(mark.Flag) != flag
	setStars := mark.Stars >= 0 && mark.Stars != stars
	if setFlag {
		if _, err := flagStatements(Flag(mark.Flag)); err != nil {
			return false, err
		}
	}
	if setStars && mark.Stars > 5 {
		return false, fmt.Errorf("rating must be between 0 and 5")
	}
	// What this run marked itself, or had taken back, is not named over: a
	// suggestion in its place would lose what undoing it needs, and would let the
	// next call mark the photo again.
	var own bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM agent_suggestions WHERE run_id = ? AND path = ? AND state IN (?, ?))`,
		by.Run(), mark.Path, suggest.Marked, suggest.TakenBack).Scan(&own); err != nil {
		return false, fmt.Errorf("failed to read what was marked: %w", err)
	}
	if own {
		return false, nil
	}
	// Older suggestions of the same maker give way, also to one that leaves the
	// photo as it is. Those of others stay.
	if _, err := tx.Exec(`UPDATE agent_suggestions SET state = ? WHERE path = ? AND state = ? AND run_id <> ? AND run_id IN
		(SELECT r.id FROM ai_runs r JOIN ai_sources s ON s.id = r.source_id
		 WHERE (s.kind, s.ref) = (SELECT kind, ref FROM ai_sources WHERE id = ?))`,
		suggest.Replaced, mark.Path, suggest.Open, by.Run(), by.Source()); err != nil {
		return false, fmt.Errorf("failed to replace older suggestions: %w", err)
	}
	if !setFlag && !setStars {
		// What the run named before is taken back by this.
		if _, err := tx.Exec(`DELETE FROM agent_suggestions WHERE run_id = ? AND path = ? AND state = ?`,
			by.Run(), mark.Path, suggest.Open); err != nil {
			return false, fmt.Errorf("failed to take back a suggestion: %w", err)
		}
		return false, nil
	}
	flagTo, starsTo := flag, stars
	if setFlag {
		flagTo = Flag(mark.Flag)
	}
	if setStars {
		starsTo = mark.Stars
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO agent_suggestions
		(run_id, path, at, set_flag, flag_from, flag_to, set_stars, stars_from, stars_to, file_size, file_modified, reason, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		by.Run(), mark.Path, now.Unix(), setFlag, string(flag), string(flagTo), setStars, stars, starsTo,
		mark.Size, mark.Modified, mark.Reason, suggest.Open); err != nil {
		return false, fmt.Errorf("failed to store a suggestion: %w", err)
	}
	return true, nil
}

// checkSuggestionLimits runs after the rows are written and fails the
// transaction, which then stores none of them. stored is how many files the call
// stored.
func checkSuggestionLimits(tx *sql.Tx, by trace.By, stored int, limits suggest.Limits, now time.Time) error {
	var ofRun, today int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM agent_suggestions WHERE run_id = ?`, by.Run()).Scan(&ofRun); err != nil {
		return fmt.Errorf("failed to count suggestions: %w", err)
	}
	if err := tx.QueryRow(`INSERT INTO agent_days (kind, ref, day, suggested)
		SELECT kind, ref, ?, ? FROM ai_sources WHERE id = ?
		ON CONFLICT (kind, ref, day) DO UPDATE SET suggested = suggested + excluded.suggested
		RETURNING suggested`, midnight(now), stored, by.Source()).Scan(&today); err != nil {
		return fmt.Errorf("failed to count the suggestions of the day: %w", err)
	}
	if today > limits.PerDay {
		return suggest.ErrTooManyToday
	}
	if ofRun > limits.PerRun {
		return suggest.ErrTooMany
	}
	return nil
}

func midnight(now time.Time) int64 {
	year, month, day := now.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location()).Unix()
}

// suggestionLine returns the line of history of a suggestion, and writes it if
// it is not there yet. Lines are written when a turn ends, and not for each
// call, so that a photo named again and again gets one line.
func suggestionLine(tx *sql.Tx, run int64, path string) (id int64, by trace.By, err error) {
	var setFlag, setStars bool
	var flagTo string
	var starsTo int
	if err := tx.QueryRow(`SELECT history_id, set_flag, flag_to, set_stars, stars_to FROM agent_suggestions
		WHERE run_id = ? AND path = ?`, run, path).Scan(&id, &setFlag, &flagTo, &setStars, &starsTo); err != nil {
		return 0, trace.By{}, fmt.Errorf("failed to read a suggestion: %w", err)
	}
	by, found, err := trace.RunBy(tx, run)
	if err != nil || !found || id != 0 {
		return id, by, err
	}
	if !setFlag {
		flagTo = ""
	}
	if !setStars {
		starsTo = -1
	}
	ids, err := trace.Record(tx, by, trace.Entry{Path: path, Action: trace.ActionSuggested, Value: trace.SuggestedValue(flagTo, starsTo)})
	if err != nil {
		return 0, trace.By{}, err
	}
	if _, err := tx.Exec(`UPDATE agent_suggestions SET history_id = ? WHERE run_id = ? AND path = ?`, ids[0], run, path); err != nil {
		return 0, trace.By{}, fmt.Errorf("failed to keep the line of a suggestion: %w", err)
	}
	return ids[0], by, nil
}

// suggestionPaths returns the files of a run in one state.
func suggestionPaths(tx *sql.Tx, query string, args ...any) (paths []string, err error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list suggestions: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close the list of suggestions: %w", closeErr)
		}
	}()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("failed to read a suggestion: %w", err)
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

// SettleSuggestions writes the history of what a run suggested, once it is over,
// and drops suggestions that are too old to keep.
func (s *SQLiteStore) SettleSuggestions(run int64) error {
	now := time.Now()
	err := s.inTransaction(func(tx *sql.Tx) error {
		paths, err := suggestionPaths(tx, `SELECT path FROM agent_suggestions WHERE run_id = ? AND history_id = 0`, run)
		if err != nil {
			return err
		}
		for _, path := range paths {
			if _, _, err := suggestionLine(tx, run, path); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM agent_suggestions WHERE (state = ? AND at < ?) OR at < ?`,
			suggest.Open, now.Add(-openSuggestionsKept).Unix(), now.Add(-suggestionsKept).Unix()); err != nil {
			return fmt.Errorf("failed to drop old suggestions: %w", err)
		}
		// The calls an assistant made are kept as long (design-trace.md, section 6).
		if _, err := tx.Exec(`DELETE FROM agent_actions WHERE at < ?`, now.Add(-suggestionsKept).Unix()); err != nil {
			return fmt.Errorf("failed to drop old calls: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM agent_days WHERE day < ?`, now.Add(-suggestionsKept).Unix()); err != nil {
			return fmt.Errorf("failed to drop old counts: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to settle the suggestions of a run: %w", err)
	}
	return nil
}

// DismissSuggestions records that the person wants none of what is still open of
// a run.
func (s *SQLiteStore) DismissSuggestions(by trace.By, run int64) error {
	err := s.record(by, func(tx *sql.Tx) error {
		paths, err := suggestionPaths(tx, `SELECT path FROM agent_suggestions WHERE run_id = ? AND state = ?`, run, suggest.Open)
		if err != nil {
			return err
		}
		lines := make([]trace.Entry, 0, len(paths))
		for _, path := range paths {
			id, _, err := suggestionLine(tx, run, path)
			if err != nil {
				return err
			}
			lines = append(lines, trace.Entry{Path: path, Action: trace.ActionDismissed, Answers: id})
		}
		if _, err := trace.Record(tx, by, lines...); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE agent_suggestions SET state = ? WHERE run_id = ? AND state = ?`,
			suggest.Dismissed, run, suggest.Open); err != nil {
			return fmt.Errorf("failed to dismiss suggestions: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to dismiss the suggestions of a run: %w", err)
	}
	return nil
}

// ChooseSuggestions keeps what the person has accepted or left out so far.
func (s *SQLiteStore) ChooseSuggestions(run int64, paths []string, choice string) error {
	if choice != suggest.ChoiceNone && choice != suggest.ChoiceAccepted && choice != suggest.ChoiceLeftOut {
		return fmt.Errorf("unknown choice %q", choice)
	}
	err := s.inTransaction(func(tx *sql.Tx) error {
		for _, path := range paths {
			if _, err := tx.Exec(`UPDATE agent_suggestions SET choice = ? WHERE run_id = ? AND path = ? AND state = ?`,
				choice, run, path, suggest.Open); err != nil {
				return fmt.Errorf("failed to keep a choice: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to keep the choices of a run: %w", err)
	}
	return nil
}

// applySuggested is what ChangeMarks does for a change that applies a
// suggestion. The mark is by whoever suggested it, approved by the person. It is
// the person's own where the change is not what was suggested: the window is not
// where a maker is decided.
func applySuggested(tx *sql.Tx, by trace.By, change *MarkChange, sessionID string, now time.Time) error {
	var setFlag, setStars bool
	var flagTo string
	var starsTo int
	found, err := optionalRow(tx.QueryRow(`SELECT set_flag, flag_to, set_stars, stars_to FROM agent_suggestions
		WHERE run_id = ? AND path = ? AND state = ?`, change.Proposal, change.Path, suggest.Open),
		&setFlag, &flagTo, &setStars, &starsTo)
	if err != nil {
		return fmt.Errorf("failed to read the suggestion for %s: %w", change.Path, err)
	}
	// A change of nothing agrees to nothing.
	matches := found && (change.SetFlag || change.SetStars) && (!change.SetFlag || setFlag && flagTo == change.FlagTo) &&
		(!change.SetStars || setStars && starsTo == change.StarsTo)
	var line int64
	var suggester trace.By
	if matches {
		if line, suggester, err = suggestionLine(tx, change.Proposal, change.Path); err != nil {
			return err
		}
		matches = suggester.Source() != 0
	}
	maker := markMaker{source: by.Source()}
	var answers int64
	if matches {
		maker = markMaker{source: suggester.Source(), approved: true}
		answers = line
	}

	var lines []trace.Entry
	if change.SetFlag {
		was, before, err := currentFlag(tx, change.Path)
		if err != nil {
			return err
		}
		next := before
		if was != Flag(change.FlagTo) {
			lines = append(lines, trace.Entry{
				Path: change.Path, Action: trace.ActionFlag, Value: change.FlagTo, Was: string(was),
				WasSource: before.source, WasApproved: before.approved, Answers: answers,
			})
			next = maker
		}
		if err := writeFlag(tx, change.Path, sessionID, Flag(change.FlagTo), next, now); err != nil {
			return err
		}
	}
	if change.SetStars {
		was, before, err := currentRating(tx, change.Path)
		if err != nil {
			return err
		}
		next := before
		if was != change.StarsTo {
			entry := starsEntry(change.Path, was, change.StarsTo, before)
			entry.Answers = answers
			lines = append(lines, entry)
			next = maker
		}
		if err := writeRating(tx, change.Path, change.StarsTo, next, now); err != nil {
			return err
		}
	}
	if _, err := trace.Record(tx, by, lines...); err != nil {
		return err
	}
	if matches {
		if _, err := tx.Exec(`UPDATE agent_suggestions SET state = ? WHERE run_id = ? AND path = ?`,
			suggest.Applied, change.Proposal, change.Path); err != nil {
			return fmt.Errorf("failed to mark a suggestion applied: %w", err)
		}
	}
	return nil
}

const selectSuggestions = `SELECT g.run_id, g.path, g.set_flag, g.flag_from, g.flag_to, g.set_stars, g.stars_from, g.stars_to,
	g.file_size, g.file_modified, g.reason, g.choice, g.state,
	EXISTS(SELECT 1 FROM selections WHERE path = g.path),
	EXISTS(SELECT 1 FROM rejected WHERE path = g.path),
	COALESCE((SELECT rating FROM ratings WHERE path = g.path), 0),
	EXISTS(SELECT 1 FROM (SELECT path, source_id, approved FROM selections UNION ALL SELECT path, source_id, approved FROM rejected) m
		JOIN ai_sources s ON s.id = m.source_id
		WHERE m.path = g.path AND m.approved = 0 AND s.kind IN ('assistant', 'connection')),
	EXISTS(SELECT 1 FROM ratings m JOIN ai_sources s ON s.id = m.source_id
		WHERE m.path = g.path AND m.approved = 0 AND s.kind IN ('assistant', 'connection'))
	FROM agent_suggestions g JOIN ai_runs r ON r.id = g.run_id `

// SuggestionsOfRun returns what one run suggested.
func (s *SQLiteStore) SuggestionsOfRun(run int64) ([]suggest.Suggestion, error) {
	return s.suggestions(selectSuggestions+`WHERE g.run_id = ? ORDER BY g.path`, run)
}

// SuggestionsOfMaker returns what the maker of a run, by its kind and id, has
// suggested about a folder, the newest first.
func (s *SQLiteStore) SuggestionsOfMaker(kind trace.Kind, ref, dir string) ([]suggest.Suggestion, error) {
	return s.suggestions(selectSuggestions+`JOIN ai_sources m ON m.id = r.source_id
		WHERE m.kind = ? AND m.ref = ? AND r.dir = ? ORDER BY g.run_id DESC, g.path`, string(kind), ref, dir)
}

// OpenSuggestionRuns returns the runs of a folder that still have open
// suggestions, the newest first.
func (s *SQLiteStore) OpenSuggestionRuns(dir string) ([]int64, error) {
	rows, err := s.suggestions(selectSuggestions+`WHERE r.dir = ? AND g.state = ? ORDER BY g.run_id DESC`, dir, suggest.Open)
	var runs []int64
	for i := range rows {
		if len(runs) == 0 || runs[len(runs)-1] != rows[i].Run {
			runs = append(runs, rows[i].Run)
		}
	}
	return runs, err
}

func (s *SQLiteStore) suggestions(query string, args ...any) (found []suggest.Suggestion, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read suggestions: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close the query of suggestions: %w", closeErr)
		}
	}()
	for rows.Next() {
		var g suggest.Suggestion
		var picked, rejected bool
		if err := rows.Scan(&g.Run, &g.Path, &g.SetFlag, &g.FlagFrom, &g.FlagTo, &g.SetStars, &g.StarsFrom, &g.StarsTo,
			&g.Size, &g.Modified, &g.Reason, &g.Choice, &g.State, &picked, &rejected, &g.Stars, &g.FlagOwn, &g.StarsOwn); err != nil {
			return nil, fmt.Errorf("failed to read a suggestion: %w", err)
		}
		g.Flag = string(flagFor(picked, rejected))
		found = append(found, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read suggestions: %w", err)
	}
	return found, nil
}
