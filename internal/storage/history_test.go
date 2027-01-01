package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The record of a photo holds what AI did and what became of it, newest first,
// and not the person's own marks.
func TestAIHistory(t *testing.T) {
	require.NoError(t, logger.Init(os.DevNull))
	store := newTestStore(t)
	person, err := store.Person()
	require.NoError(t, err)
	model, err := store.StartRun(trace.NewRun{Source: trace.Source{Kind: trace.KindOwn, Name: "CullSnap", Model: "models"}, Kind: trace.RunScore, Dir: "/p"})
	require.NoError(t, err)
	require.NoError(t, store.SaveAIScore(model, &AIScore{PhotoPath: "/p/a.jpg", SharpnessScore: 0.5}))
	require.NoError(t, store.SaveAIScore(model, &AIScore{PhotoPath: "/p/b.jpg", SharpnessScore: 0.5}))
	require.NoError(t, store.SetFlags(person, []string{"/p/a.jpg"}, "s", FlagPick))
	require.NoError(t, store.DeleteAIDataForPhoto(person, "/p/a.jpg", trace.WhyAsked))

	lines, err := store.AIHistory("/p/a.jpg", 0, 50)
	require.NoError(t, err)
	require.Len(t, lines, 2)
	assert.Equal(t, trace.ActionCleared, lines[0].Action)
	assert.Equal(t, trace.KindPerson, lines[0].Source.Kind)
	assert.Equal(t, trace.ActionScored, lines[1].Action)
	assert.Equal(t, "CullSnap", lines[1].Source.Name)
	assert.Positive(t, lines[1].At)

	earlier, err := store.AIHistory("/p/a.jpg", lines[0].ID, 50)
	require.NoError(t, err)
	assert.Equal(t, lines[1:], earlier)
	first, err := store.AIHistory("/p/a.jpg", 0, 1)
	require.NoError(t, err)
	assert.Equal(t, lines[:1], first)
	none, err := store.AIHistory("/p/unknown.jpg", 0, 50)
	require.NoError(t, err)
	assert.Empty(t, none)
}
