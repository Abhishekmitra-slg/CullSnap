package storage

import (
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A run says who did it, on how many photos and what its own stage cost.
func TestAIRuns(t *testing.T) {
	require.NoError(t, logger.Init(os.DevNull))
	store := newTestStore(t)
	provider := trace.Source{Kind: trace.KindProvider, Name: "OpenAI", Model: "gpt"}
	start := func(source trace.Source, kind trace.RunKind, ledger string) trace.By {
		by, err := store.StartRun(trace.NewRun{Source: source, Kind: kind, Dir: "/p", LedgerRun: ledger})
		require.NoError(t, err)
		return by
	}
	describe := start(provider, trace.RunDescribe, "ticket")
	require.NoError(t, store.SaveVLMScore(describe, VLMScoreRow{PhotoPath: "/p/a.jpg", FolderPath: "/p"}))
	require.NoError(t, store.EndRun(describe, trace.OutcomeDone, 1))
	rank := start(provider, trace.RunRank, "ticket")
	own := start(trace.Source{Kind: trace.KindOwn, Name: "CullSnap"}, trace.RunScore, "")
	start(trace.Source{Kind: trace.KindOwn, Name: "CullSnap"}, trace.RunPeople, "")
	for _, e := range []struct {
		stage string
		cost  budget.Money
	}{{"describe", 300}, {"rank", 40}} {
		entry := budget.Entry{RunID: "ticket", Stage: e.stage, Month: "2026-05", ProviderID: "openai-1", ProviderName: "OpenAI", Model: "gpt", Priced: true}
		actual := budget.Amount{InputTokens: 10, OutputTokens: 5, Cost: e.cost}
		ok, err := store.ReserveAIUsage(entry, actual, budget.Limits{})
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, store.SettleAIUsage(entry, actual, actual, 1, 1))
	}

	runs, err := store.AIRuns(0, 50)
	require.NoError(t, err)
	require.Len(t, runs, 3, "forgetting people is no AI work")
	assert.Equal(t, []int64{own.Run(), rank.Run(), describe.Run()}, []int64{runs[0].ID, runs[1].ID, runs[2].ID})
	assert.Equal(t, budget.Money(40), runs[1].Cost)
	assert.Equal(t, budget.Money(300), runs[2].Cost)
	assert.Equal(t, int64(15), runs[2].Tokens)
	assert.Equal(t, trace.OutcomeDone, runs[2].Outcome)
	assert.Equal(t, "OpenAI", runs[2].Source.Name)
	assert.Zero(t, runs[0].Cost)
	assert.False(t, runs[0].Unpriced)

	older, err := store.AIRuns(runs[1].ID, 50)
	require.NoError(t, err)
	assert.Equal(t, runs[2:], older)

	photos, err := store.RunPhotos(describe.Run())
	require.NoError(t, err)
	assert.Equal(t, []string{"/p/a.jpg"}, photos)
	none, err := store.RunPhotos(rank.Run())
	require.NoError(t, err)
	assert.Empty(t, none)
}
