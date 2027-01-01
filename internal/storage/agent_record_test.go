package storage

import (
	"cullsnap/internal/trace"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheRecordOfATurn(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	in := int64(12)
	require.NoError(t, s.SaveAgentTurn(trace.TurnUse{Run: claude.Run(), Calls: 3, Pictures: 1, TokensIn: &in}))
	require.NoError(t, s.SaveAgentAction(claude.Run(), "photo.view", "run", 1, "ok"))

	var calls, actions int
	var tokensIn, tokensOut *int64
	require.NoError(t, s.db.QueryRow(`SELECT calls, tokens_in, tokens_out FROM agent_turns WHERE run_id = ?`, claude.Run()).
		Scan(&calls, &tokensIn, &tokensOut))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM agent_actions WHERE run_id = ?`, claude.Run()).Scan(&actions))
	assert.Equal(t, 3, calls)
	assert.Equal(t, &in, tokensIn)
	assert.Nil(t, tokensOut, "not reported is not zero")
	assert.Equal(t, 1, actions)
}

// The calls an assistant made are not kept for ever.
func TestOldCallsAreDropped(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	require.NoError(t, s.SaveAgentAction(claude.Run(), "photo.view", "run", 1, "ok"))
	require.NoError(t, s.SaveAgentAction(claude.Run(), "marks.set", "run", 0, "ok"))
	_, err := s.db.Exec(`UPDATE agent_actions SET at = at - ? WHERE action = 'photo.view'`, int64(suggestionsKept.Seconds())+60)
	require.NoError(t, err)

	require.NoError(t, s.SettleSuggestions(claude.Run()))
	var kept string
	require.NoError(t, s.db.QueryRow(`SELECT group_concat(action) FROM agent_actions`).Scan(&kept))
	assert.Equal(t, "marks.set", kept)
}
