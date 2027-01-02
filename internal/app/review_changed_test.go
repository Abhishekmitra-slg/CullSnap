package app

import (
	"cullsnap/internal/suggest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A program of the person's suggests also where assistants are switched off, so
// what reads and closes its suggestions must not be.
func TestSuggestionsAreTheWindowsWithoutTheAssistantsSwitch(t *testing.T) {
	f := newAssistantApp(t)
	f.suggestPicks(t)
	waiting, err := f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	run := waiting[0].Run
	t.Setenv(agentsSwitch, "")

	_, err = f.GetOpenProposals(f.dir)
	require.NoError(t, err)
	proposal, err := f.GetProposal(run)
	require.NoError(t, err)
	assert.Equal(t, f.dir, proposal.Folder)
	require.NoError(t, f.SetProposalChoices(run, []string{proposal.Rows[0].Path}, suggest.ChoiceLeftOut))

	before := len(f.emitted("review:changed"))
	require.NoError(t, f.DismissProposal(run))
	told := f.emitted("review:changed")
	require.Len(t, told, before+1, "the window is told")
	assert.Equal(t, runChanged{Run: run, Folder: f.dir}, told[before])
}
