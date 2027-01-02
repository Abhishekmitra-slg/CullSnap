package llm_test

import (
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/secrets"
	"errors"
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
		"no endpoint":     {[]llmtest.Step{llmtest.Error(http.StatusNotFound, "x", "")}, llm.ErrNoTools, []string{"release"}, llm.NoModel},
		"no endpoint, picture": {
			[]llmtest.Step{call, llmtest.Error(http.StatusNotFound, "x", "")},
			llm.ErrNoTools,
			[]string{"settle", "release"},
			llm.NoModel,
		},
		"conflict":   {[]llmtest.Step{llmtest.Error(http.StatusConflict, "x", "")}, nil, []string{"release"}, llm.BadRequest},
		"too early":  {[]llmtest.Step{llmtest.Error(http.StatusTooEarly, "x", "")}, nil, []string{"release"}, llm.BadRequest},
		"rate limit": {[]llmtest.Step{llmtest.RetryAfter(1)}, nil, []string{"release"}, llm.RateLimit},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(test.steps...)
			secret, err := secrets.NewKey("sk-test-0123456789")
			require.NoError(t, err)
			profile, ok := llm.ProfileByID("openai")
			require.True(t, ok)
			profile.ChatAPI = "" // these answers are those of Chat Completions
			p, err := providers.New(s.Endpoint(profile, secret))
			require.NoError(t, err)
			c, ok := p.(llm.Chatter)
			require.True(t, ok)

			var ended []string
			got, err := llm.TestTools(context.Background(), c, "test-model", profile.Dialect, "",
				func(context.Context, int64, int64) (llm.Reservation, error) { return held{&ended}, nil })
			assert.Equal(t, test.ended, ended)
			if test.kind != 0 {
				var failed *llm.Error
				require.ErrorAs(t, err, &failed)
				assert.Equal(t, test.kind, failed.Kind)
				assert.Equal(t, test.want != nil, errors.Is(err, llm.ErrNoTools))
			}
			switch {
			case test.want != nil:
				require.ErrorIs(t, err, test.want)
			case test.kind == 0:
				require.NoError(t, err)
				assert.Equal(t, int64(800), got.PictureTokens)
				assert.Equal(t, llm.ToolProbeVersion, got.Version)
				assert.Equal(t, "test-model", got.Model)
			}
		})
	}
}

// Some models take tools only with another effort than they are asked with.
func TestProbeToolsEffort(t *testing.T) {
	s := llmtest.New(t)
	s.Script(
		llmtest.Error(http.StatusBadRequest, "x", ""),
		llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "a", Name: "show_picture", Arguments: `{}`}}}),
		llmtest.Answer(`{"leftShape":"circle","leftColour":"red","rightShape":"square","rightColour":"blue"}`),
	)
	secret, err := secrets.NewKey("sk-test-0123456789")
	require.NoError(t, err)
	profile, ok := llm.ProfileByID("openai")
	require.True(t, ok)
	profile.ChatAPI = "" // these answers are those of Chat Completions
	p, err := providers.New(s.Endpoint(profile, secret))
	require.NoError(t, err)
	c, ok := p.(llm.Chatter)
	require.True(t, ok)

	var ended []string
	dialect := profile.Dialect
	dialect.Effort = "" // as the test without tools leaves it after a refusal
	got, err := llm.TestTools(context.Background(), c, "test-model", dialect, profile.ToolEffort,
		func(context.Context, int64, int64) (llm.Reservation, error) { return held{&ended}, nil })
	require.NoError(t, err)
	assert.Equal(t, "none", got.Dialect.Effort)
	assert.Equal(t, []string{"release", "settle", "settle"}, ended)
	requests := s.Requests()
	require.Len(t, requests, 3)
	assert.NotContains(t, string(requests[0].Body), "reasoning_effort")
	assert.Contains(t, string(requests[2].Body), `"reasoning_effort":"none"`)
}

// Without money held for it, no request of the test is sent.
func TestProbeToolsNeedsMoney(t *testing.T) {
	s := llmtest.New(t)
	secret, err := secrets.NewKey("sk-test-0123456789")
	require.NoError(t, err)
	profile, ok := llm.ProfileByID("openai")
	require.True(t, ok)
	profile.ChatAPI = "" // these answers are those of Chat Completions
	p, err := providers.New(s.Endpoint(profile, secret))
	require.NoError(t, err)
	c, ok := p.(llm.Chatter)
	require.True(t, ok)
	_, err = llm.TestTools(context.Background(), c, "test-model", profile.Dialect, "",
		func(context.Context, int64, int64) (llm.Reservation, error) { return nil, assert.AnError })
	require.ErrorIs(t, err, assert.AnError)
	assert.Zero(t, s.Count())
}
