package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/image"
	"cullsnap/internal/outbound"
	"cullsnap/internal/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What an assistant sees is what agent.ConsentVersion stands for. Another line,
// or pictures that show more, is another sheet: raise that version, so that
// people are asked again.
func TestWhatAnAssistantSeesGoesWithTheVersionOfTheYes(t *testing.T) {
	f, _, _ := newFoundApp(t)
	consent, err := f.GetAgentConsent("codex", "")
	require.NoError(t, err)
	assert.Equal(t, 2, consent.Version)
	assert.Equal(t, 1, outbound.ContentVersion)
	assert.Equal(t, []string{"pictures", "faces", "people", "exposure", "marks", "ai", "instructions"}, consent.Sees)
}

func TestTheSheetSaysWhatIsKnownOfTheProgram(t *testing.T) {
	f, _, codex := newFoundApp(t)

	known, err := f.GetAgentConsent("codex", "")
	require.NoError(t, err)
	assert.Equal(t, "OpenAI", known.SendsTo)
	assert.NotEmpty(t, known.CanStill)
	assert.NotEmpty(t, known.StillSends)
	assert.False(t, known.Custom)
	assert.False(t, known.Unchecked)
	assert.Nil(t, known.Sample)

	// A found one of a version that nothing says.
	found, err := f.FindAgents()
	require.NoError(t, err)
	offered, err := f.GetAgentConsent(found[0].ID, "")
	require.NoError(t, err)
	assert.Equal(t, "Codex", offered.Name)
	assert.True(t, offered.Unchecked)
	require.NoError(t, f.AddFoundAgent(found[0].ID, agent.ConsentVersion))
	added, err := f.GetAgentConsent("codex", "")
	require.NoError(t, err)
	assert.True(t, added.Unchecked)
	// Each version that was not tried, offered and added.
	for version, unchecked := range map[string]bool{"0.1.0": true, "999.0.0": true, "2.18.0": false} {
		writeCodexPackage(t, filepath.Dir(codex), version)
		added, err = f.GetAgentConsent("codex", "")
		require.NoError(t, err)
		assert.Equal(t, unchecked, added.Unchecked, "added %s", version)
		again, err := f.FindAgents()
		require.NoError(t, err)
		offered, err = f.GetAgentConsent(again[0].ID, "")
		require.NoError(t, err)
		assert.Equal(t, unchecked, offered.Unchecked, "offered %s", version)
	}

	own := program(t, t.TempDir(), "mine", "x")
	f.agents.pick = func() (string, error) { return own, nil }
	chosen, err := f.ChooseCustomAgent()
	require.NoError(t, err)
	custom, err := f.GetAgentConsent(chosen.ID, "")
	require.NoError(t, err)
	assert.Equal(t, &AgentConsent{Version: agent.ConsentVersion, Name: "mine", Sees: known.Sees, Custom: true}, custom)
	require.NoError(t, f.AddCustomAgent(chosen.ID, nil, agent.ConsentVersion))
	again, err := f.GetAgentConsent(customAssistants(t, f)[0].ID, "")
	require.NoError(t, err)
	assert.Equal(t, custom, again)

	_, err = f.GetAgentConsent("p999", "")
	assert.ErrorIs(t, err, errUnknownAssistant)
}

func TestTheSheetShowsAPhotoOfAnOpenFolderOnly(t *testing.T) {
	f, _, _ := newFoundApp(t)
	thumbs, err := image.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	f.thumbCache = thumbs
	photo := filepath.Join(f.dir, "one.jpg")

	consent, err := f.GetAgentConsent("codex", photo)
	require.NoError(t, err)
	require.NotNil(t, consent.Sample)
	assert.True(t, strings.HasPrefix(consent.Sample.Src, "data:image/jpeg;base64,"))

	data, err := os.ReadFile(photo)
	require.NoError(t, err)
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	require.NoError(t, os.WriteFile(outside, data, 0o600))
	_, err = f.GetAgentConsent("codex", outside)
	assert.Error(t, err)
}

// A key that a program could read is said; one held only while the app runs is not.
func TestTheSheetSaysThatKeysAreStored(t *testing.T) {
	f, _, _ := newFoundApp(t)
	stored := func() bool {
		consent, err := f.GetAgentConsent("codex", "")
		require.NoError(t, err)
		return consent.StoredKeys
	}
	assert.False(t, stored())
	untilQuit, err := f.store.SaveAIProvider(storage.AIProvider{ID: "held", Name: "Gemini", Profile: "gemini"})
	require.NoError(t, err)
	f.setSessionKey(untilQuit.ID, true)
	assert.False(t, stored())
	saved, err := f.store.SaveAIProvider(storage.AIProvider{ID: "one", Name: "OpenAI", Profile: "openai", KeyHint: "abcd"})
	require.NoError(t, err)
	assert.True(t, stored())
	// Another key until quit leaves the first in the keychain.
	f.setSessionKey(saved.ID, true)
	assert.True(t, stored())
}

// The sheet claims the lock for what CullSnap installs and for nothing else, and
// what it installed starts only inside it.
func TestTheLockIsClaimedAndAsked(t *testing.T) {
	f, _, _ := newFoundApp(t)
	f.agents.lockSupported = func() bool { return true }

	known, err := f.GetAgentConsent("codex", "")
	require.NoError(t, err)
	assert.True(t, known.Locked)
	held, err := f.GetAgentConsent("claude", "")
	require.NoError(t, err)
	assert.False(t, held.Locked)
}

func TestAnInstalledAssistantStartsLockedIn(t *testing.T) {
	f := newAssistantApp(t)
	f.agents.lockSupported = func() bool { return true }
	added, found, err := f.store.Agent("codex")
	require.NoError(t, err)
	require.True(t, found)
	known, err := f.assistantCatalog()
	require.NoError(t, err)
	codex, ok := known.Agent("codex")
	require.True(t, ok)

	program, _, err := f.App.program(context.Background(), added, codex)
	require.NoError(t, err)
	assert.True(t, program.Confine)
	assert.NotEmpty(t, program.Dirs)
}
