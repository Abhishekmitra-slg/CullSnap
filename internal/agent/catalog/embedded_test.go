package catalog

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultCatalog(t *testing.T) {
	c, err := Default()
	require.NoError(t, err)
	var ids []string
	for i := range c.Agents {
		a := &c.Agents[i]
		ids = append(ids, a.ID)
		assert.Len(t, a.Install.Platforms, len(platforms), a.ID)
		// What the person is told to install themselves is what CullSnap would install.
		assert.Contains(t, a.Manual.Command, "@"+a.Install.Version, a.ID)
		assert.Contains(t, a.Manual.Command, "--ignore-scripts", a.ID)
		published, err := time.Parse(time.DateOnly, a.Install.Published)
		require.NoError(t, err)
		assert.True(t, published.Before(time.Now()), a.ID)
	}
	assert.Equal(t, []string{"codex", "gemini", "claude"}, ids)

	// Google ended its sign-in for personal accounts and forbids it to other
	// software, so Gemini is offered with an API key only.
	gemini, ok := c.Agent("gemini")
	require.True(t, ok)
	assert.Equal(t, []string{"gemini-api-key"}, gemini.SignIn.AuthMethods)
	assert.Equal(t, "GEMINI_API_KEY", gemini.SignIn.KeyVariable)
	assert.NotContains(t, gemini.Launch.PassEnv, "GEMINI_API_KEY")
}

// Each offered agent sends to one company, which the screen names before the
// person agrees.
func TestWhereEachAgentSends(t *testing.T) {
	c, err := Default()
	require.NoError(t, err)
	got := map[string]string{}
	for i := range c.Agents {
		got[c.Agents[i].ID] = c.Agents[i].SendsTo
	}
	assert.Equal(t, map[string]string{"codex": "OpenAI", "gemini": "Google", "claude": "Anthropic"}, got)
}

// What an agent still sends was read in one release, so a new pin needs a new
// look: measure again, as tools/agentcatalog says.
func TestWhatIsStillSentWasReadInThePinnedRelease(t *testing.T) {
	c, err := Default()
	require.NoError(t, err)
	for i := range c.Agents {
		a := &c.Agents[i]
		if notice := a.Lockdown.StillSends; notice != nil {
			assert.NotEmpty(t, notice.Text, a.ID)
			assert.Equal(t, a.Install.Version, notice.ReadIn, a.ID)
		}
	}
	codex, ok := c.Agent("codex")
	require.True(t, ok)
	assert.NotNil(t, codex.Lockdown.StillSends)
}

// Every offered agent starts with its reports to its maker switched off: the
// person asked CullSnap for help with their photos, not for that. Codex takes
// these from its settings file; as settings of one conversation they did
// nothing.
func TestReportingIsSwitchedOff(t *testing.T) {
	c, err := Default()
	require.NoError(t, err)
	want := map[string]struct {
		env   map[string]string
		files map[string][]string
	}{
		// https://code.claude.com/docs/en/data-usage#telemetry-services
		"claude": {env: map[string]string{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"}},
		// bundle/docs/reference/configuration.md of the pinned version.
		"gemini": {files: map[string][]string{".gemini/settings.json": {`"usageStatisticsEnabled": false`}}},
		"codex": {files: map[string][]string{"config.toml": {
			"check_for_update_on_startup = false", "[analytics]\nenabled = false", "[feedback]\nenabled = false",
			`metrics_exporter = "none"`, "plugins = false", "remote_plugin = false",
		}}},
	}
	for i := range c.Agents {
		a := &c.Agents[i]
		expected, ok := want[a.ID]
		require.True(t, ok, "a new agent needs its reporting switched off: %s", a.ID)
		for name, value := range expected.env {
			assert.Equal(t, value, a.Launch.Env[name], "%s: %s", a.ID, name)
		}
		for file, settings := range expected.files {
			for _, setting := range settings {
				assert.Contains(t, a.Lockdown.Files[file], setting, "%s: %s", a.ID, file)
			}
		}
	}
}
