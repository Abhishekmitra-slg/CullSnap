package llm_test

import (
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/secrets"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeTools(t *testing.T) {
	const shapes = `{"leftShape":"circle","leftColour":"red","rightShape":"square","rightColour":"blue"}`
	call := llmtest.Complete(llmtest.Completion{
		Calls: []llmtest.ToolCall{
			{ID: "a", Name: "show_picture", Arguments: `{}`}, {ID: "b", Name: "show_picture", Arguments: `{}`},
		},
	})
	see := llmtest.Complete(llmtest.Completion{Text: shapes, PromptTokens: 900, CompletionTokens: 20})
	for name, test := range map[string]struct {
		steps []llmtest.Step
		want  error
		ended []string
		kind  llm.Kind
	}{
		"works":           {[]llmtest.Step{call, see}, nil, []string{"settle", "settle"}, 0},
		"no call":         {[]llmtest.Step{llmtest.Answer(shapes)}, llm.ErrNoTools, []string{"settle"}, 0},
		"wrong tool":      {[]llmtest.Step{llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "a", Name: "other", Arguments: `{}`}}})}, llm.ErrNoTools, []string{"settle"}, 0},
		"tools refused":   {[]llmtest.Step{llmtest.Error(http.StatusBadRequest, "x", "tools")}, llm.ErrNoTools, []string{"release"}, 0},
		"picture refused": {[]llmtest.Step{call, llmtest.Error(http.StatusBadRequest, "x", "")}, llm.ErrNoTools, []string{"settle", "release"}, 0},
		"can't see":       {[]llmtest.Step{call, llmtest.Answer(`{"leftShape":"square","leftColour":"red","rightShape":"circle","rightColour":"blue"}`)}, llm.ErrCantSee, []string{"settle", "settle"}, 0},
		"calls again":     {[]llmtest.Step{call, call}, llm.ErrUnreadable, []string{"settle", "settle"}, 0},
		"rate limit":      {[]llmtest.Step{llmtest.RetryAfter(1)}, nil, []string{"release"}, llm.RateLimit},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(test.steps...)
			secret, err := secrets.NewKey("sk-test-0123456789")
			require.NoError(t, err)
			profile, ok := llm.ProfileByID("openai")
			require.True(t, ok)
			p, err := providers.New(s.Endpoint(profile, secret))
			require.NoError(t, err)
			c, ok := p.(llm.Chatter)
			require.True(t, ok)

			var ended []string
			got, err := llm.TestTools(context.Background(), c, "test-model", profile.Dialect,
				func(context.Context, int64, int64) (llm.Reservation, error) { return held{&ended}, nil })
			assert.Equal(t, test.ended, ended)
			switch {
			case test.kind != 0:
				var failed *llm.Error
				require.ErrorAs(t, err, &failed)
				assert.Equal(t, test.kind, failed.Kind)
			case test.want != nil:
				require.ErrorIs(t, err, test.want)
			default:
				require.NoError(t, err)
				assert.Equal(t, int64(800), got.PictureTokens)
				assert.Equal(t, llm.ToolProbeVersion, got.Version)
				assert.Equal(t, "test-model", got.Model)
			}
		})
	}
}

// Without money held for it, no request of the test is sent.
func TestProbeToolsNeedsMoney(t *testing.T) {
	s := llmtest.New(t)
	secret, err := secrets.NewKey("sk-test-0123456789")
	require.NoError(t, err)
	profile, ok := llm.ProfileByID("openai")
	require.True(t, ok)
	p, err := providers.New(s.Endpoint(profile, secret))
	require.NoError(t, err)
	c, ok := p.(llm.Chatter)
	require.True(t, ok)
	_, err = llm.TestTools(context.Background(), c, "test-model", profile.Dialect,
		func(context.Context, int64, int64) (llm.Reservation, error) { return nil, assert.AnError })
	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, s.Count())
}
