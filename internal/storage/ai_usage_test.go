package storage

import (
	"cullsnap/internal/budget"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAIUsage(t *testing.T) {
	store := newStoreAt(t, filepath.Join(t.TempDir(), "cullsnap.db"))
	e := budget.Entry{RunID: "r", Stage: "describe", Month: "2026-12", ProviderID: "p", ProviderName: "P", Model: "m", Priced: true}
	hold := budget.Amount{InputTokens: 10, OutputTokens: 5, Cost: 100}

	require.Error(t, store.SettleAIUsage(e, hold, hold, 1, 1), "nothing was reserved")

	// A negative hold must not make room.
	ok, err := store.ReserveAIUsage(e, budget.Amount{InputTokens: -100, Cost: -100}, budget.Limits{})
	require.NoError(t, err)
	require.True(t, ok)

	for range 2 {
		ok, err = store.ReserveAIUsage(e, hold, budget.Limits{MonthCost: 200})
		require.NoError(t, err)
		require.True(t, ok)
	}
	ok, err = store.ReserveAIUsage(e, hold, budget.Limits{MonthCost: 200})
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, store.SettleAIUsage(e, hold, budget.Amount{InputTokens: 7, OutputTokens: 3, Cost: 40}, 1, 1))
	got, err := store.AIUsageOfMonth("p", "2026-12")
	require.NoError(t, err)
	assert.Equal(t, budget.Usage{Requests: 1, Photos: 1, InputTokens: 7 + 15, OutputTokens: 3, Cost: 140}, got)

	// Another provider and another month are counted apart.
	for _, key := range [][2]string{{"q", "2026-12"}, {"p", "2027-01"}} {
		got, err = store.AIUsageOfMonth(key[0], key[1])
		require.NoError(t, err)
		assert.Zero(t, got)
	}

	// Removing the provider and clearing the descriptions keep the record.
	require.NoError(t, store.DeleteAIProvider("p"))
	require.NoError(t, store.ClearAllVLMData(actor(store)))
	got, err = store.AIUsageOfMonth("p", "2026-12")
	require.NoError(t, err)
	assert.Equal(t, budget.Money(140), got.Cost)
}

func TestAIUsageRows(t *testing.T) {
	store := newStoreAt(t, filepath.Join(t.TempDir(), "cullsnap.db"))
	entry := func(month, provider, run, stage string) budget.Entry {
		return budget.Entry{RunID: run, Stage: stage, Month: month, ProviderID: provider, ProviderName: "Name " + provider, Model: "m", Priced: provider == "a"}
	}
	// Added out of order.
	entries := []budget.Entry{
		entry("2027-01", "a", "r4", "describe"),
		entry("2026-12", "b", "r1", "describe"),
		entry("2026-12", "a", "r3", "rank"),
		entry("2026-11", "a", "r0", "describe"),
		entry("2026-12", "a", "r3", "describe"),
		entry("2026-12", "a", "r2", "describe"),
	}
	hold := budget.Amount{InputTokens: 10, OutputTokens: 5, Cost: 100}
	for _, e := range entries {
		ok, err := store.ReserveAIUsage(e, hold, budget.Limits{})
		require.NoError(t, err)
		require.True(t, ok)
	}
	// One row with a settled request and an open hold.
	ok, err := store.ReserveAIUsage(entries[5], hold, budget.Limits{})
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, store.SettleAIUsage(entries[5], hold, budget.Amount{InputTokens: 7, OutputTokens: 3, Cost: 40}, 1, 2))

	tests := []struct {
		name, since, until string
		want               []budget.Entry
	}{
		{"one month", "2026-12", "2026-12", []budget.Entry{entries[5], entries[4], entries[2], entries[1]}},
		{"across the year", "2026-12", "2027-01", []budget.Entry{entries[5], entries[4], entries[2], entries[1], entries[0]}},
		{"all", "0000-00", "9999-99", []budget.Entry{entries[3], entries[5], entries[4], entries[2], entries[1], entries[0]}},
		{"none", "2025-01", "2025-12", nil},
		{"wrong way round", "2027-01", "2026-11", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := store.AIUsageRows(tc.since, tc.until)
			require.NoError(t, err)
			var got []budget.Entry
			for _, r := range rows {
				got = append(got, r.Entry)
				assert.Positive(t, r.UpdatedAt)
			}
			assert.Equal(t, tc.want, got)
		})
	}

	rows, err := store.AIUsageRows("2026-12", "2026-12")
	require.NoError(t, err)
	require.Len(t, rows, 4)
	mixed := rows[0]
	mixed.UpdatedAt = 0
	assert.Equal(t, budget.UsageRow{
		Entry: entries[5], Requests: 1, Photos: 2, InputTokens: 7, OutputTokens: 3,
		Cost: 40, ReservedCost: 100, ReservedTokens: 15,
	}, mixed)
}
