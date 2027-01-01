package trace

import (
	"cullsnap/internal/logger"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RunKind is what a run does.
type RunKind string

// The kinds of run.
const (
	RunScore      RunKind = "score"
	RunDescribe   RunKind = "describe"
	RunRank       RunKind = "rank"
	RunSimilar    RunKind = "similar"
	RunMove       RunKind = "move"
	RunExport     RunKind = "export"
	RunTurn       RunKind = "turn"
	RunConnection RunKind = "connection"
	RunPeople     RunKind = "people"
	RunClear      RunKind = "clear"
)

// Outcome is how a run ended. A run without one that this process is not running
// did not finish.
type Outcome string

// The outcomes of a run.
const (
	OutcomeDone    Outcome = "done"
	OutcomePartial Outcome = "partial"
	OutcomeStopped Outcome = "stopped"
	OutcomeLimit   Outcome = "limit"
	OutcomeFailed  Outcome = "failed"
)

// NewRun describes a piece of work by one source as it starts.
type NewRun struct {
	Source Source
	Kind   RunKind
	// Dir is the folder the run is about, "" for none.
	Dir string
	// PartOf is the first run of the same job, 0 for that run itself.
	PartOf int64
	// AskedBy is the run of an assistant or program whose request the person
	// approved, 0 where the person started the work.
	AskedBy int64
	// LedgerRun is the run in ai_usage, "" where no money could be spent.
	LedgerRun string
}

// StartRun records that work begins, and returns who does it.
func StartRun(tx *sql.Tx, r NewRun) (By, error) {
	source, err := sourceID(tx, r.Source)
	if err != nil {
		return By{}, err
	}
	result, err := tx.Exec(`INSERT INTO ai_runs (source_id, kind, dir, part_of, asked_by, ledger_run, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		source, string(r.Kind), r.Dir, r.PartOf, r.AskedBy, r.LedgerRun, time.Now().Unix())
	if err != nil {
		return By{}, fmt.Errorf("failed to record the start of a run: %w", err)
	}
	run, err := result.LastInsertId()
	if err != nil {
		return By{}, fmt.Errorf("failed to read the id of a run: %w", err)
	}
	logger.Log.Debug("trace: run started", "run", run, "kind", r.Kind, "source", r.Source.Kind)
	return By{source: source, run: run}, nil
}

// EndRun records how the run of by ended and how many photos it worked on.
func EndRun(tx *sql.Tx, by By, outcome Outcome, photos int) error {
	if err := by.Check(); err != nil {
		return err
	}
	if by.run == 0 {
		return fmt.Errorf("failed to end a run: a key or click has none")
	}
	if _, err := tx.Exec(`UPDATE ai_runs SET ended_at = ?, outcome = ?, photos = ? WHERE id = ?`,
		time.Now().Unix(), string(outcome), photos, by.run); err != nil {
		return fmt.Errorf("failed to record the end of a run: %w", err)
	}
	logger.Log.Debug("trace: run ended", "run", by.run, "outcome", outcome, "photos", photos)
	return nil
}

// Within returns by with a run of its own about dir, for a change that is about a
// folder and not about one photo: the line of history has no other way to name
// it. A by that already has a run keeps it.
func Within(tx *sql.Tx, by By, kind RunKind, dir string) (By, error) {
	if err := by.Check(); err != nil {
		return By{}, err
	}
	if by.run != 0 {
		return by, nil
	}
	now := time.Now().Unix()
	result, err := tx.Exec(`INSERT INTO ai_runs (source_id, kind, dir, started_at, ended_at, outcome) VALUES (?, ?, ?, ?, ?, ?)`,
		by.source, string(kind), dir, now, now, string(OutcomeDone))
	if err != nil {
		return By{}, fmt.Errorf("failed to record a change of a folder: %w", err)
	}
	run, err := result.LastInsertId()
	if err != nil {
		return By{}, fmt.Errorf("failed to read the id of a run: %w", err)
	}
	return By{source: by.source, run: run}, nil
}

// RunBy returns who does the run with this id, for a line that is written about
// its work later, such as a suggestion that the person applies. found is false
// for a run that the record no longer has.
func RunBy(tx *sql.Tx, run int64) (by By, found bool, err error) {
	var source int64
	err = tx.QueryRow(`SELECT source_id FROM ai_runs WHERE id = ?`, run).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return By{}, false, nil
	}
	if err != nil {
		return By{}, false, fmt.Errorf("failed to read who did a run: %w", err)
	}
	return By{source: source, run: run}, true, nil
}

// SuggestedValue is the value of a suggested line. flag is empty where no flag
// was suggested, and stars below 0 where no stars were.
func SuggestedValue(flag string, stars int) string {
	var parts []string
	if flag != "" {
		parts = append(parts, "flag="+flag)
	}
	if stars >= 0 {
		parts = append(parts, fmt.Sprintf("stars=%d", stars))
	}
	return strings.Join(parts, " ")
}

// IsPerson reports whether by is the person at the window, who alone can agree
// to a suggestion.
func IsPerson(tx *sql.Tx, by By) (bool, error) {
	if by.run != 0 {
		return false, nil
	}
	var kind string
	err := tx.QueryRow(`SELECT kind FROM ai_sources WHERE id = ?`, by.source).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read who acts: %w", err)
	}
	return Kind(kind) == KindPerson, nil
}

// ContinueRun is for work that a run adds later. It reports false for a run that
// is over, that the record no longer has or that is about another folder than
// dir. A run that lost its folder, as clearing the record does, gets dir again.
func ContinueRun(tx *sql.Tx, by By, dir string) (bool, error) {
	var current string
	var ended int64
	err := tx.QueryRow(`SELECT dir, ended_at FROM ai_runs WHERE id = ?`, by.run).Scan(&current, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read a run: %w", err)
	}
	if ended != 0 || current != "" && current != dir {
		return false, nil
	}
	if current == "" {
		if _, err := tx.Exec(`UPDATE ai_runs SET dir = ? WHERE id = ?`, dir, by.run); err != nil {
			return false, fmt.Errorf("failed to set the folder of a run: %w", err)
		}
	}
	return true, nil
}

// TurnUse is what one turn of an assistant used. A nil number was not
// reported, which is not the same as zero.
type TurnUse struct {
	Run                              int64
	Calls, Pictures                  int
	TokensIn, TokensOut, TokensTotal *int64
	Cost                             *float64
	CostCurrency                     string
}
