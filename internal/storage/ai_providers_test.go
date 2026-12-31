package storage

import (
	"cullsnap/internal/budget"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAIProviderCRUD(t *testing.T) {
	store := newStoreAt(t, filepath.Join(t.TempDir(), "cullsnap.db"))

	list, err := store.ListAIProviders()
	require.NoError(t, err)
	assert.Empty(t, list)
	_, err = store.GetAIProvider("openai-1")
	require.ErrorIs(t, err, ErrAIProviderNotFound)

	first := AIProvider{
		ID: "openai-1", Profile: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", PlainHTTP: true,
		Auth: "bearer", Model: "m", KeyHint: "1234",
		Price:       budget.Price{Input: 100, Output: 500, Known: true},
		PriceSource: "bundled", PriceDate: "2026-12-31",
		LimitCost: DefaultAILimitCost, LimitTokens: DefaultAILimitTokens,
		Probe: `{"v":1}`, Consent: `{"version":1}`,
	}
	saved, err := store.SaveAIProvider(first)
	require.NoError(t, err)
	assert.Equal(t, int64(1), saved.Revision)
	assert.Positive(t, saved.CreatedAt)
	got, err := store.GetAIProvider("openai-1")
	require.NoError(t, err)
	assert.Equal(t, saved, got)

	// A second provider without a price or limits.
	second, err := store.SaveAIProvider(AIProvider{ID: "custom-1", Profile: "custom", Name: "Mine", BaseURL: "http://localhost:1", CreatedAt: saved.CreatedAt + 1})
	require.NoError(t, err)
	assert.False(t, second.Price.Known)
	list, err = store.ListAIProviders()
	require.NoError(t, err)
	assert.Equal(t, []AIProvider{saved, second}, list)

	changed := saved
	changed.Model, changed.Consent, changed.Price = "n", "", budget.Price{}
	changed.CreatedAt = 5 // kept as it was
	changed, err = store.SaveAIProvider(changed)
	require.NoError(t, err)
	assert.Equal(t, int64(2), changed.Revision)
	assert.Equal(t, saved.CreatedAt, changed.CreatedAt)
	got, err = store.GetAIProvider("openai-1")
	require.NoError(t, err)
	assert.Equal(t, changed, got)

	// A save based on the older row must not bring back the consent.
	_, err = store.SaveAIProvider(saved)
	require.ErrorIs(t, err, ErrAIProviderChanged)
	_, err = store.SaveAIProvider(first)
	require.ErrorIs(t, err, ErrAIProviderChanged, "adding an id that is taken")
	got, err = store.GetAIProvider("openai-1")
	require.NoError(t, err)
	assert.Equal(t, changed, got)

	_, err = store.SaveAIProvider(AIProvider{})
	require.Error(t, err)

	require.NoError(t, store.DeleteAIProvider("openai-1"))
	require.NoError(t, store.DeleteAIProvider("openai-1"))
	_, err = store.GetAIProvider("openai-1")
	require.ErrorIs(t, err, ErrAIProviderNotFound)
	_, err = store.SaveAIProvider(changed)
	require.ErrorIs(t, err, ErrAIProviderNotFound, "a late save must not bring a removed provider back")
}
