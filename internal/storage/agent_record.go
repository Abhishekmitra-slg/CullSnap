package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"fmt"
	"time"
)

// SaveAgentTurn records what a turn used.
func (s *SQLiteStore) SaveAgentTurn(turn trace.TurnUse) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO agent_turns
			(run_id, calls, pictures, tokens_in, tokens_out, tokens_total, cost_amount, cost_currency)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			turn.Run, turn.Calls, turn.Pictures, turn.TokensIn, turn.TokensOut, turn.TokensTotal, turn.Cost, turn.CostCurrency)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to record a turn: %w", err)
	}
	return nil
}

// SaveAgentAction records one tool call of a run. action, decision and result
// are CullSnap's own words: nothing a program said is stored.
func (s *SQLiteStore) SaveAgentAction(run int64, action, decision string, photos int, result string) error {
	err := s.inTransaction(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO agent_actions (run_id, at, action, decision, photos, result) VALUES (?, ?, ?, ?, ?, ?)`,
			run, time.Now().Unix(), action, decision, photos, result)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to record a tool call: %w", err)
	}
	return nil
}
