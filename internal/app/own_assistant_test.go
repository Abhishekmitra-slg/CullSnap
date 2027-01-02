package app

import (
	"context"
	"cullsnap/internal/llm/llmtest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newOwnApp has a folder open and a provider that CullSnap's assistant is set up
// with and agreed to.
func newOwnApp(t *testing.T) *cloudFixture {
	t.Helper()
	t.Setenv(agentsSwitch, "1")
	t.Setenv(ownAssistantSwitch, "1")
	f := newCloudApp(t, 2)
	f.a.FolderAllowed = func(string) bool { return true }
	f.a.agents.shown.Store(filepath.Clean(f.folder))
	t.Cleanup(func() { f.a.closeAssistant(context.Background()) })

	f.server.Script(
		llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "call_1", Name: "show_picture", Arguments: "{}"}}}),
		llmtest.Answer(probeAnswer))
	result, err := f.a.TestOwnAssistant(f.id, "")
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
	asked, err := f.a.GetOwnAssistantConsent("")
	require.NoError(t, err)
	require.Contains(t, asked.Sent, "conversation")
	require.NoError(t, f.a.AgreeToOwnAssistant(asked.Version, asked.Host))
	return f
}

func (f *cloudFixture) talk(t *testing.T, text string) error {
	t.Helper()
	_, err := f.a.AskAssistant(AssistantPrompt{Text: text})
	return err
}

func TestOwnAssistantAnswers(t *testing.T) {
	f := newOwnApp(t)
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.True(t, setup.Tested && setup.Agreed)
	assert.Equal(t, "gpt-6-luna", setup.Model)
	assert.InDelta(t, 0.5, setup.LimitUSD, 1e-9)

	before := len(f.server.Requests())
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.server.Script(llmtest.Answer("Two photos."))
	require.NoError(t, f.talk(t, "How many photos?"))
	require.Len(t, f.server.Requests(), before+1)
	assert.Contains(t, string(f.server.Requests()[before].Body), "How many photos?")
}

func TestOwnAssistantStopsAtItsLimit(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.SetOwnAssistantLimit(0.000001))
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	before := len(f.server.Requests())
	require.NoError(t, f.talk(t, "Go"))
	assert.Len(t, f.server.Requests(), before, "nothing is sent beyond the limit")
}

func TestOwnAssistantNeedsTheAgreement(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	require.NoError(t, f.a.WithdrawAIConsent(f.id))
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.False(t, setup.Agreed)

	before := len(f.server.Requests())
	require.Error(t, f.talk(t, "Go"))
	assert.Len(t, f.server.Requests(), before)
	require.ErrorIs(t, f.a.StartAssistant(ownAssistantID, f.folder), errOwnNotReady)
}

func TestOwnAssistantIsHiddenWithoutItsSwitch(t *testing.T) {
	f := newOwnApp(t)
	t.Setenv(ownAssistantSwitch, "")
	_, err := f.a.GetOwnAssistant()
	require.ErrorIs(t, err, errOwnAssistantOff)
	require.ErrorIs(t, f.a.StartAssistant(ownAssistantID, f.folder), errOwnAssistantOff)
}
