package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only a mark that is there now counts, under who gave it, and one from a file
// is nobody's.
func TestMarkMakers(t *testing.T) {
	require.NoError(t, logger.Init(os.DevNull))
	store := newTestStore(t)
	person := actor(store)
	assistant, err := store.StartRun(trace.NewRun{Source: trace.Source{Kind: trace.KindAssistant, Name: "Claude"}, Kind: trace.RunTurn, Dir: "/s"})
	require.NoError(t, err)
	program, err := store.StartRun(trace.NewRun{Source: trace.Source{Kind: trace.KindConnection, Name: "Script"}, Kind: trace.RunConnection, Dir: "/s"})
	require.NoError(t, err)
	var file trace.By
	require.NoError(t, store.inTransaction(func(tx *sql.Tx) (err error) {
		file, err = trace.File(tx)
		return err
	}))
	require.NoError(t, err)

	require.NoError(t, store.SaveSelection(assistant, "/s/a.jpg", "/s", true))
	require.NoError(t, store.SaveRating(person, "/s/a.jpg", 3))
	require.NoError(t, store.SetFlags(program, []string{"/s/sub/b.jpg"}, "/s", FlagReject))
	require.NoError(t, store.SaveRating(person, "/s/sub/b.jpg", 2))
	require.NoError(t, store.SaveRating(person, "/s/sub/b.jpg", 0))
	require.NoError(t, store.SaveRating(file, "/s/c.jpg", 4))
	require.NoError(t, store.SaveRating(person, "/s2/d.jpg", 1))

	makers, err := store.MarkMakers("/s")
	require.NoError(t, err)
	assert.Equal(t, map[string]MarkMaker{
		"/s/a.jpg":     {Flag: FlagPick, FlagBy: trace.KindAssistant, Stars: 3, StarsBy: trace.KindPerson},
		"/s/sub/b.jpg": {Flag: FlagReject, FlagBy: trace.KindConnection},
	}, makers)
}
