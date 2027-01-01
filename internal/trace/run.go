package trace

import (
	"cullsnap/internal/logger"
	"database/sql"
	"fmt"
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
