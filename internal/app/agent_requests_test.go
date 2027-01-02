package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/assistant"
	"cullsnap/internal/review"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestsAreAnsweredByWhatThePersonDoes(t *testing.T) {
	t.Setenv(agentsSwitch, "1")
	a := photoInfoApp(t)
	dir := t.TempDir()
	add := func(caller, kind string, files ...string) string {
		t.Helper()
		id, err := a.review.Requests().Add(review.NewRequest{Caller: caller, Detail: review.Detail{Kind: kind, Folder: dir, Files: files, Count: 2}})
		require.NoError(t, err)
		return id
	}
	titles := func() []string {
		t.Helper()
		requests, err := a.GetAgentRequests()
		require.NoError(t, err)
		var titles []string
		for _, r := range requests {
			assert.Equal(t, assistant.RequestOpen, r.State)
			titles = append(titles, r.Title)
		}
		return titles
	}
	add("c1", actions.AskRejects)
	export := add("c1", actions.AskExport, filepath.Join(dir, "a.jpg"))
	paid := add("c1", actions.AskPaid)
	assert.Equal(t, []string{
		"A program asks to move 2 photos you rejected aside.",
		"A program asks to export 2 photos.",
		"A program asks to analyze the photos not analyzed yet with your AI provider.",
	}, titles())

	a.movedForRequest(actions.AskRejects, t.TempDir(), 2) // another folder
	a.exportedForRequest([]string{filepath.Join(dir, "other.jpg")})
	a.exportedForRequest(nil)
	require.Len(t, titles(), 3)

	a.movedForRequest(actions.AskRejects, dir, 2)
	a.exportedForRequest([]string{filepath.Join(dir, "a.jpg")})
	require.Len(t, titles(), 1)
	require.NoError(t, a.DeclineAgentRequest(paid))
	require.NoError(t, a.DeclineAgentRequest(export), "a late no changes nothing")
	assert.Empty(t, titles())

	answer, err := a.review.Requests().Wait(t.Context(), "c1", export, 0)
	require.NoError(t, err)
	assert.Equal(t, actions.Request{State: actions.RequestDone, Outcome: "Exported. Files: 1"}, answer)
	answer, err = a.review.Requests().Wait(t.Context(), "c1", paid, 0)
	require.NoError(t, err)
	assert.Equal(t, actions.RequestDeclined, answer.State)
}

func TestRequestsAreClosedWithBothSwitchedOff(t *testing.T) {
	t.Setenv(agentsSwitch, "")
	a := photoInfoApp(t)
	_, err := a.GetAgentRequests()
	require.ErrorIs(t, err, errAssistantsOff)
	require.ErrorIs(t, a.DeclineAgentRequest("r1"), errAssistantsOff)
}
