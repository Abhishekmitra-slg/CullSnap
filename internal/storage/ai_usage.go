package storage

import (
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"time"
)

var _ budget.Ledger = (*SQLiteStore)(nil)

// noAILimit is what the statement compares with where there is no limit.
const noAILimit = int64(1) << 62

func aiLimit(limit int64) int64 {
	if limit == 0 {
		return noAILimit
	}
	return limit
}

// ReserveAIUsage adds hold to the row of e if every limit still allows it. It is
// one statement, so that two windows can't both take the last room.
func (s *SQLiteStore) ReserveAIUsage(e budget.Entry, hold budget.Amount, limits budget.Limits) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A negative hold would make room for others.
	cost := max(int64(hold.Cost), 0)
	tokens := max(hold.InputTokens, 0) + max(hold.OutputTokens, 0)

	result, err := s.db.Exec(`INSERT INTO ai_usage
		(run_id, stage, month, provider_id, provider_name, model, priced, reserved_cost, reserved_tokens, updated_at)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10
		WHERE (SELECT COALESCE(SUM(cost + reserved_cost), 0) FROM ai_usage WHERE provider_id = ?4 AND month = ?3) + ?8 <= ?11
		  AND (SELECT COALESCE(SUM(input_tokens + output_tokens + reserved_tokens), 0) FROM ai_usage WHERE provider_id = ?4 AND month = ?3) + ?9 <= ?12
		  AND (SELECT COALESCE(SUM(cost + reserved_cost), 0) FROM ai_usage WHERE run_id = ?1) + ?8 <= ?13
		  AND (SELECT COALESCE(SUM(input_tokens + output_tokens + reserved_tokens), 0) FROM ai_usage WHERE run_id = ?1) + ?9 <= ?14
		ON CONFLICT (run_id, stage, month) DO UPDATE SET
		  reserved_cost = reserved_cost + excluded.reserved_cost,
		  reserved_tokens = reserved_tokens + excluded.reserved_tokens,
		  updated_at = excluded.updated_at`,
		e.RunID, e.Stage, e.Month, e.ProviderID, e.ProviderName, e.Model, e.Priced, cost, tokens, time.Now().Unix(),
		aiLimit(int64(limits.MonthCost)), aiLimit(limits.MonthTokens),
		aiLimit(int64(limits.RunCost)), aiLimit(limits.RunTokens))
	if err != nil {
		return false, fmt.Errorf("failed to reserve AI usage: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to check the AI usage reservation: %w", err)
	}
	return rows == 1, nil
}

// SettleAIUsage replaces hold, which was reserved for e, by actual. requests is 0
// if nothing was billed.
func (s *SQLiteStore) SettleAIUsage(e budget.Entry, hold, actual budget.Amount, requests, photos int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	result, err := s.db.Exec(`UPDATE ai_usage SET
		  reserved_cost = MAX(reserved_cost - ?4, 0),
		  reserved_tokens = MAX(reserved_tokens - ?5, 0),
		  requests = requests + ?6,
		  photos = photos + ?7,
		  input_tokens = input_tokens + ?8,
		  output_tokens = output_tokens + ?9,
		  cost = cost + ?10,
		  updated_at = ?11
		WHERE run_id = ?1 AND stage = ?2 AND month = ?3`,
		e.RunID, e.Stage, e.Month,
		max(int64(hold.Cost), 0), max(hold.InputTokens, 0)+max(hold.OutputTokens, 0),
		max(requests, 0), max(photos, 0),
		max(actual.InputTokens, 0), max(actual.OutputTokens, 0), max(int64(actual.Cost), 0),
		time.Now().Unix())
	if err != nil {
		return fmt.Errorf("failed to settle AI usage: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check the settled AI usage: %w", err)
	}
	if rows != 1 {
		return fmt.Errorf("failed to settle AI usage: nothing was reserved for stage %s of this run", e.Stage)
	}
	if logger.Log != nil {
		logger.Log.Debug("storage: settled AI usage", "provider", e.ProviderID, "stage", e.Stage,
			"requests", requests, "input", actual.InputTokens, "output", actual.OutputTokens, "cost", int64(actual.Cost))
	}
	return nil
}

// AIUsageRows returns the record from month since to month until, both included
// and written as "2026-12", ordered by month, provider, run and stage.
func (s *SQLiteStore) AIUsageRows(since, until string) (usage []budget.UsageRow, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT run_id, stage, month, provider_id, provider_name, model, priced,
		  requests, photos, input_tokens, output_tokens, cost, reserved_cost, reserved_tokens, updated_at
		FROM ai_usage WHERE month >= ? AND month <= ?
		ORDER BY month, provider_id, run_id, stage`, since, until)
	if err != nil {
		return nil, fmt.Errorf("failed to query AI usage: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var r budget.UsageRow
		if err := rows.Scan(&r.RunID, &r.Stage, &r.Month, &r.ProviderID, &r.ProviderName, &r.Model, &r.Priced,
			&r.Requests, &r.Photos, &r.InputTokens, &r.OutputTokens, &r.Cost, &r.ReservedCost, &r.ReservedTokens,
			&r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to read AI usage: %w", err)
		}
		usage = append(usage, r)
	}
	return usage, rows.Err()
}

// AIUsageOfMonth is what counts against the month's limits. Holds that have not
// ended count as spent: their cost in Cost, and their tokens, which are not kept
// apart, in InputTokens.
func (s *SQLiteStore) AIUsageOfMonth(providerID, month string) (budget.Usage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var u budget.Usage
	err := s.db.QueryRow(`SELECT
		  COALESCE(SUM(requests), 0),
		  COALESCE(SUM(photos), 0),
		  COALESCE(SUM(input_tokens + reserved_tokens), 0),
		  COALESCE(SUM(output_tokens), 0),
		  COALESCE(SUM(cost + reserved_cost), 0),
		  COALESCE(MAX(priced = 0 AND (requests > 0 OR reserved_tokens > 0)), 0)
		FROM ai_usage WHERE provider_id = ? AND month = ?`, providerID, month).
		Scan(&u.Requests, &u.Photos, &u.InputTokens, &u.OutputTokens, &u.Cost, &u.Unpriced)
	if err != nil {
		return budget.Usage{}, fmt.Errorf("failed to read AI usage: %w", err)
	}
	return u, nil
}
