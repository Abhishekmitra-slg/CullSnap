package llm_test

import (
	"bytes"
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/secrets"
	"encoding/json"
	"errors"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const seen = `{"leftShape":"circle","leftColour":"red","rightShape":"square","rightColour":"blue"}`

type held struct{ ended *[]string }

func (h held) Settle(llm.Usage) error { *h.ended = append(*h.ended, "settle"); return nil }
func (h held) Release() error         { *h.ended = append(*h.ended, "release"); return nil }
func (h held) Keep() error            { *h.ended = append(*h.ended, "keep"); return errors.New("disk full") }

func probe(t *testing.T, s *llmtest.Server, start llm.Dialect) (llm.Probe, []string, error) {
	t.Helper()
	p, err := providers.New(customEndpoint(s))
	require.NoError(t, err)
	var ended []string
	got, err := llm.Test(context.Background(), p, "test-model", start,
		func(_ context.Context, maxInput, maxOutput int64) (llm.Reservation, error) {
			assert.Greater(t, maxInput, int64(4096))
			assert.EqualValues(t, 4096, maxOutput)
			return held{&ended}, nil
		})
	return got, ended, err
}

// asked lists the dialect of every question the server got.
func asked(t *testing.T, s *llmtest.Server) []string {
	t.Helper()
	var out []string
	for _, r := range s.Requests() {
		if r.Method != "POST" {
			continue
		}
		var body map[string]any
		require.NoError(t, json.Unmarshal(r.Body, &body))
		d := "text"
		if f, ok := body["response_format"].(map[string]any); ok {
			d = f["type"].(string)
		}
		if _, ok := body["max_tokens"]; ok {
			d += " max_tokens"
		}
		if e, ok := body["reasoning_effort"].(string); ok {
			d += " " + e
		}
		out = append(out, d)
	}
	return out
}

func TestProbePicture(t *testing.T) {
	img, err := jpeg.Decode(bytes.NewReader(llm.ProbePicture))
	require.NoError(t, err)
	assert.Equal(t, 1024, img.Bounds().Dx())
	assert.Equal(t, 1024, img.Bounds().Dy())
	r, _, b, _ := img.At(272, 512).RGBA()
	assert.Greater(t, r, b*3, "red on the left")
	r, _, b, _ = img.At(752, 512).RGBA()
	assert.Greater(t, b, r*3, "blue on the right")
}

func TestProbe(t *testing.T) {
	start := llm.Dialect{Answer: llm.AnswerSchema, MaxTokens: llm.MaxTokens, Effort: "low"}

	t.Run("first way", func(t *testing.T) {
		s := llmtest.New(t)
		s.Script(llmtest.Complete(llmtest.Completion{Text: seen, PromptTokens: 850, CompletionTokens: 20}))
		got, ended, err := probe(t, s, start)
		require.NoError(t, err)
		assert.Equal(t, start, got.Dialect)
		assert.EqualValues(t, 850, got.PictureTokens)
		assert.Equal(t, "test-model", got.Model)
		assert.Equal(t, llm.ProbeVersion, got.Version)
		assert.Equal(t, []string{"settle"}, ended)
	})

	t.Run("one thing at a time", func(t *testing.T) {
		s := llmtest.New(t)
		refuse := llmtest.Error(400, "unsupported", "")
		s.Script(refuse, refuse, refuse, refuse, llmtest.Answer("Sure:\n```json\n"+seen+"\n```"))
		got, ended, err := probe(t, s, start)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"json_schema max_tokens low", "json_schema max_tokens", "json_schema", "json_object", "text",
		}, asked(t, s))
		assert.Equal(t, llm.Dialect{Answer: llm.AnswerText, MaxTokens: llm.MaxCompletionTokens}, got.Dialect)
		assert.Equal(t, []string{"release", "release", "release", "release", "settle"}, ended)
	})

	t.Run("the field that the error names", func(t *testing.T) {
		s := llmtest.New(t)
		s.Script(
			llmtest.Error(400, "", "response_format.json_schema"), llmtest.Error(422, "", "max_tokens"),
			llmtest.Error(400, "", "reasoning_effort"), llmtest.Answer(seen),
		)
		_, _, err := probe(t, s, start)
		require.NoError(t, err)
		assert.Equal(t, []string{"json_schema max_tokens low", "json_object max_tokens low", "json_object low", "json_object"}, asked(t, s))
	})

	t.Run("at most five", func(t *testing.T) {
		s := llmtest.New(t)
		s.Default(llmtest.Error(400, "", "max_tokens"))
		_, _, err := probe(t, s, start)
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, llm.BadRequest, failed.Kind)
		assert.Len(t, asked(t, s), 5)
	})

	t.Run("nothing left to change", func(t *testing.T) {
		s := llmtest.New(t)
		s.Default(llmtest.Error(400, "", ""))
		_, _, err := probe(t, s, llm.Dialect{Answer: llm.AnswerText})
		require.Error(t, err)
		assert.Len(t, asked(t, s), 2)
	})

	for name, tt := range map[string]struct {
		step  llmtest.Step
		want  error
		ended string
	}{
		"wrong":   {llmtest.Answer(`{"leftShape":"triangle","leftColour":"green","rightShape":"circle","rightColour":"red"}`), llm.ErrCantSee, "settle"},
		"words":   {llmtest.Answer("I can't see a picture."), llm.ErrUnreadable, "settle"},
		"empty":   {llmtest.Answer("{}"), llm.ErrUnreadable, "settle"},
		"cut off": {llmtest.Complete(llmtest.Completion{Text: seen, Finish: "length"}), llm.ErrUnreadable, "settle"},
		"refused": {llmtest.Complete(llmtest.Completion{Refusal: "no", NoUsage: true}), llm.ErrUnreadable, "keep"},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(tt.step)
			_, ended, err := probe(t, s, start)
			assert.ErrorIs(t, err, tt.want)
			assert.Equal(t, []string{tt.ended}, ended)
		})
	}

	t.Run("no usage told", func(t *testing.T) {
		s := llmtest.New(t)
		s.Script(llmtest.Complete(llmtest.Completion{Text: seen, NoUsage: true}))
		got, _, err := probe(t, s, start)
		require.NoError(t, err)
		assert.EqualValues(t, 4096, got.PictureTokens)
	})

	t.Run("lost answer is not asked again", func(t *testing.T) {
		s := llmtest.New(t)
		s.Script(llmtest.Drop())
		_, ended, err := probe(t, s, start)
		require.Error(t, err)
		assert.Equal(t, []string{"keep"}, ended)
		assert.Len(t, asked(t, s), 1)
	})

	t.Run("model list", func(t *testing.T) {
		for status, kind := range map[int]llm.Kind{400: llm.Auth, 401: llm.Auth, 503: llm.Unavailable} {
			s := llmtest.New(t)
			s.ScriptModels(llmtest.Error(status, "", ""))
			// With a key, a 400 can mean that it is refused.
			key, err := secrets.NewKey("sk-probe-0123456789")
			require.NoError(t, err)
			e := customEndpoint(s)
			e.Key = key
			p, err := providers.New(e)
			require.NoError(t, err)
			var ended []string
			_, err = llm.Test(context.Background(), p, "test-model", start,
				func(context.Context, int64, int64) (llm.Reservation, error) { return held{&ended}, nil })
			var failed *llm.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, kind, failed.Kind, status)
			assert.Empty(t, ended)
			assert.Empty(t, asked(t, s))
		}
		s := llmtest.New(t)
		s.ScriptModels(llmtest.Error(404, "", ""))
		s.Script(llmtest.Answer(seen))
		_, _, err := probe(t, s, start)
		assert.NoError(t, err)
	})

	t.Run("no money for it", func(t *testing.T) {
		s := llmtest.New(t)
		p, err := providers.New(customEndpoint(s))
		require.NoError(t, err)
		limit := errors.New("limit")
		_, err = llm.Test(context.Background(), p, "m", llm.Dialect{},
			func(context.Context, int64, int64) (llm.Reservation, error) { return nil, limit })
		assert.ErrorIs(t, err, limit)
		assert.Empty(t, asked(t, s))
	})
}
