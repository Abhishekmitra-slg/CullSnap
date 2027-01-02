package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/assistant"
	"cullsnap/internal/review"
	"cullsnap/internal/storage"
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
		"A program asks to move 2 rejected photos aside.",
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

func TestAChangeThePersonMakesAnswersItsRequest(t *testing.T) {
	t.Setenv(agentsSwitch, "1")
	a := photoInfoApp(t)
	dir := t.TempDir()
	first, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Unnamed 1"})
	require.NoError(t, err)
	second, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Ada"})
	require.NoError(t, err)
	add := func(kind, name string, people ...int) {
		t.Helper()
		_, err := a.review.Requests().Add(review.NewRequest{Caller: "c1", Detail: review.Detail{Kind: kind, Folder: dir, People: people, Name: name}})
		require.NoError(t, err)
	}
	add(actions.AskMerge, "", int(first), int(second))
	add(actions.AskName, "Bo", int(first))
	add(actions.AskHide, "", int(second))

	requests, err := a.GetAgentRequests()
	require.NoError(t, err)
	require.Len(t, requests, 3)
	assert.Equal(t, "A program asks to merge Unnamed 1 into Ada.", requests[0].Title)
	assert.Equal(t, "A program asks to name Unnamed 1 “Bo”.", requests[1].Title)
	assert.Equal(t, "A program asks to hide Ada.", requests[2].Title)

	require.NoError(t, a.RenameFaceCluster(int(first), "Bo"))
	require.NoError(t, a.HideFaceCluster(int(second), false))
	requests, err = a.GetAgentRequests()
	require.NoError(t, err)
	require.Len(t, requests, 2, "showing someone hides nobody")
	require.NoError(t, a.HideFaceCluster(int(second), true))
	require.NoError(t, a.MergeFaceClusters(int(second), int(first)))
	requests, err = a.GetAgentRequests()
	require.NoError(t, err)
	assert.Empty(t, requests)
}

func TestOnlyTheAskedSettingAndFolderAnswerTheirRequests(t *testing.T) {
	t.Setenv(agentsSwitch, "1")
	a := photoInfoApp(t)
	dir, other := t.TempDir(), t.TempDir()
	add := func(d review.Detail) string {
		t.Helper()
		d.Folder = dir
		id, err := a.review.Requests().Add(review.NewRequest{Caller: "c1", Detail: d})
		require.NoError(t, err)
		return id
	}
	setting := add(review.Detail{Kind: actions.AskSetting, Name: "exportRAW", Value: "true"})
	add(review.Detail{Kind: actions.AskOpen, Files: []string{other}})
	show := add(review.Detail{Kind: actions.AskShow, Name: "aiProviders"})

	requests, err := a.GetAgentRequests()
	require.NoError(t, err)
	require.Len(t, requests, 3)
	assert.Equal(t, "A program asks to turn on “Export the RAW file of a picked JPEG or HEIC”.", requests[0].Title)
	assert.Equal(t, "A program asks you to open Settings, AI providers.", requests[2].Title)

	a.settingForRequest("exportRAW", "false")
	a.settingForRequest("exportSidecars", "true")
	a.openedForRequest(dir)
	require.NoError(t, a.AcknowledgeAgentRequest(setting), "only a request to show is answered so")
	assert.Len(t, a.review.Requests().Waiting(), 3)

	a.settingForRequest("exportRAW", "true")
	a.openedForRequest(other)
	require.NoError(t, a.AcknowledgeAgentRequest(show))
	assert.Empty(t, a.review.Requests().Waiting())
}

func TestEveryAskableSettingHasAValueAndAName(t *testing.T) {
	values, err := agentLibrary{photoInfoApp(t)}.Settings(t.Context())
	require.NoError(t, err)
	for key, askable := range actions.AskableSettings() {
		_, read := values[key]
		assert.Equal(t, askable, read, key)
		assert.Equal(t, askable, settingNames[key] != "", key)
	}
}

func TestACardOfARequestThatEndedIsClosed(t *testing.T) {
	t.Setenv(agentsSwitch, "1")
	a := photoInfoApp(t)
	var closed []assistant.RequestEvent
	a.work.SetEmitter(func(name string, data ...any) {
		if event, ok := data[0].(assistant.RequestEvent); ok && name == assistant.EventRequest {
			closed = append(closed, event)
		}
	})
	live, err := a.review.Requests().Add(review.NewRequest{Caller: "c1", Detail: review.Detail{Kind: actions.AskImport}})
	require.NoError(t, err)
	a.asked.byID = map[string]assistant.RequestEvent{
		"r9": {ID: "r9", State: assistant.RequestOpen}, live: {ID: live, State: assistant.RequestOpen},
	}
	a.closeEndedRequests()
	require.Len(t, closed, 1)
	assert.Equal(t, "r9", closed[0].ID)
	assert.Equal(t, assistant.RequestClosed, closed[0].State)
	assert.Equal(t, "No longer waiting", closed[0].Outcome, "one that is forgotten")
	a.closeEndedRequests()
	assert.Len(t, closed, 1)
	require.True(t, a.review.Requests().Answer(live, actions.RequestDone, "Done"))
	a.closeEndedRequests()
	require.Len(t, closed, 2)
	assert.Equal(t, "Done", closed[1].Outcome, "what became of it, whoever looks")
}

func TestOnlyTheCardThatSwitchesStarsInFilesOnSaysWhatFollows(t *testing.T) {
	d := review.Detail{Kind: actions.AskSetting, Name: "ratingsInXMP", Value: "true"}
	assert.Contains(t, requestEffect(&d), "asks before it makes files")
	d.Value = "false"
	assert.Empty(t, requestEffect(&d))
	d.Name, d.Value = "exportRAW", "true"
	assert.Empty(t, requestEffect(&d))
}
