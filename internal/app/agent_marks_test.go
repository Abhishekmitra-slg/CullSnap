package app

import (
	"cullsnap/internal/storage"
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStarsSetAndTakenBackReachTheRatingFile(t *testing.T) {
	t.Setenv(agentsSwitch, "1")
	a, dir, photos := ratingApp(t, "a.CR3")
	by, err := a.store.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindAssistant, Ref: "codex"}, Kind: trace.RunTurn, Dir: dir,
	})
	require.NoError(t, err)
	info, err := os.Stat(photos[0])
	require.NoError(t, err)
	stored, err := a.store.SuggestAndMark(by, dir, []suggest.Mark{{
		Path: photos[0], Flag: string(storage.FlagNone), Stars: 4, Size: info.Size(), Modified: info.ModTime().UnixNano(),
	}}, suggest.Limits{PerRun: 10, PerDay: 10})
	require.NoError(t, err)

	rating := func() string {
		a.syncForTest(nil)
		data, err := os.ReadFile(strings.TrimSuffix(photos[0], filepath.Ext(photos[0])) + ".xmp")
		require.NoError(t, err)
		return string(data)
	}
	reviewWindow{a}.Marked(by.Run(), dir, stored.Changes)
	assert.Contains(t, rating(), `xmp:Rating="4"`)

	_, err = a.UndoAssistantMarks(by.Run())
	require.ErrorIs(t, err, errUnknownProposal, "the folder is not open")

	a.PathAllowed = func(string) bool { return true }
	a.FolderAllowed = func(string) bool { return true }
	a.agents.shown.Store(dir)
	_, err = a.UndoAssistantMarks(by.Run())
	require.NoError(t, err)
	assert.NotContains(t, rating(), `xmp:Rating="4"`)
}
