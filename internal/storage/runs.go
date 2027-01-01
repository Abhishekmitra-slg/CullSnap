package storage

import (
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
)

// RunRow is one piece of work that an AI did, with who did it.
type RunRow struct {
	ID        int64
	Kind      trace.RunKind
	Dir       string
	StartedAt int64 // Unix seconds
	Outcome   trace.Outcome
	Photos    int
	Source    trace.Source
	// Cost and Tokens are what the run's requests used, 0 for a run that could
	// spend nothing. Unpriced says that Cost is too low.
	Cost     budget.Money
	Tokens   int64
	Unpriced bool
	// HeldCost and HeldTokens are still held for requests that were not
	// settled. LedgerRun names the run in the ledger, so that the caller, who
	// knows which runs are at work, can decide whether they count as used.
	HeldCost   budget.Money
	HeldTokens int64
	LedgerRun  string
	// CountedLater says that a later part of the same confirmed run, after a
	// pause, shares the ledger's figures: they are shown there, and are 0 here.
	CountedLater bool
}

// AIRuns returns the work of CullSnap's models, providers, assistants and
// connected programs, newest first: at most limit runs, and with before above 0
// only those older than that run. Changes of a folder that are no AI work, such
// as forgetting people, are not among them.
//
// Money comes from the ledger, not from the runs: the describe and rank runs of
// one analysis share a ledger run and each takes the part of its own stage.
func (s *SQLiteStore) AIRuns(before int64, limit int) (runs []RunRow, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT r.id, r.kind, r.dir, r.started_at, r.outcome, r.photos,
			s.kind, s.ref, s.name, s.model, s.sends_to,
			COALESCE(SUM(u.cost), 0), COALESCE(SUM(u.input_tokens + u.output_tokens), 0), COALESCE(MIN(u.priced), 1),
			COALESCE(SUM(u.reserved_cost), 0), COALESCE(SUM(u.reserved_tokens), 0), r.ledger_run,
			r.ledger_run <> '' AND EXISTS (SELECT 1 FROM ai_runs n
				WHERE n.ledger_run = r.ledger_run AND n.kind = r.kind AND n.id > r.id)
		FROM ai_runs r
		JOIN ai_sources s ON s.id = r.source_id
		LEFT JOIN ai_usage u ON r.ledger_run <> '' AND u.run_id = r.ledger_run AND u.stage = r.kind
		WHERE s.kind IN (?, ?, ?, ?) AND r.kind IN (?, ?, ?, ?, ?) AND (? <= 0 OR r.id < ?)
		GROUP BY r.id ORDER BY r.id DESC LIMIT ?`,
		string(trace.KindOwn), string(trace.KindProvider), string(trace.KindAssistant), string(trace.KindConnection),
		string(trace.RunScore), string(trace.RunDescribe), string(trace.RunRank), string(trace.RunTurn), string(trace.RunConnection),
		before, before, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to read the runs: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	for rows.Next() {
		var run RunRow
		var priced bool
		if err := rows.Scan(&run.ID, &run.Kind, &run.Dir, &run.StartedAt, &run.Outcome, &run.Photos,
			&run.Source.Kind, &run.Source.Ref, &run.Source.Name, &run.Source.Model, &run.Source.SendsTo,
			&run.Cost, &run.Tokens, &priced,
			&run.HeldCost, &run.HeldTokens, &run.LedgerRun, &run.CountedLater); err != nil {
			return nil, fmt.Errorf("failed to read a run: %w", err)
		}
		run.Unpriced = !priced
		if run.CountedLater {
			run.Cost, run.Tokens, run.HeldCost, run.HeldTokens = 0, 0, 0, 0
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the runs: %w", err)
	}
	logger.Log.Debug("storage: read runs", "before", before, "runs", len(runs))
	return runs, nil
}

// RunPhotos returns the photos that the record has a line of the run for, under
// their names of today.
func (s *SQLiteStore) RunPhotos(run int64) (paths []string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT DISTINCT p.path FROM photo_history h
		JOIN history_photos p ON p.id = h.photo_id
		WHERE h.run_id = ? AND p.gone = 0 AND p.path <> '' ORDER BY p.path`, run)
	if err != nil {
		return nil, fmt.Errorf("failed to read the photos of a run: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("failed to read a photo of a run: %w", err)
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the photos of a run: %w", err)
	}
	logger.Log.Debug("storage: read the photos of a run", "run", run, "photos", len(paths))
	return paths, nil
}
