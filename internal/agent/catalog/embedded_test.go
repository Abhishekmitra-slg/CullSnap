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
