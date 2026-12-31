//go:build conformance

package conformance

import (
	"bytes"
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/secrets"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	maxOutput = 4096
	// smallOutput is far less than the long answer that is asked for under it.
	smallOutput     = 128
	messageOverhead = 200
)

var (
	describeSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["description","score"],` +
		`"properties":{"description":{"type":"string"},"score":{"type":"number","description":"0 to 1"}}}`)
	rankSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["order"],` +
		`"properties":{"order":{"type":"array","items":{"type":"integer"},"description":"picture numbers, best first"}}}`)
)

// picture draws one of the test's pictures. They are drawings, not photos.
func picture(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1024, 683))
	for y := range 683 {
		for x := range 1024 {
			c := color.RGBA{uint8(x / 4), uint8(y / 3), uint8(60 * n), 255}
			if dx, dy := x-250*n, y-340; dx*dx+dy*dy < 150*150 {
				c = color.RGBA{250, 250, 250, 255}
			}
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}))
	return out.Bytes()
}

// free counts nothing: the run is by hand and costs a few cents.
type free struct{ t *testing.T }

func (f free) Settle(u llm.Usage) error {
	f.t.Logf("test request: %d in, %d out", u.Input, u.Output)
	assert.LessOrEqual(f.t, u.Output, int64(maxOutput), "billed output is above MaxOutput")
	return nil
}
func (free) Release() error { return nil }
func (free) Keep() error    { return nil }

func env(id, name string) string {
	return os.Getenv("CULLSNAP_CONFORMANCE_" + strings.ToUpper(id) + "_" + name)
}

func TestConformance(t *testing.T) {
	for _, profile := range llm.Profiles() {
		t.Run(profile.ID, func(t *testing.T) { run(t, profile) })
	}
}

func run(t *testing.T, profile llm.Profile) {
	rawKey, baseURL, model := env(profile.ID, "KEY"), profile.BaseURL, env(profile.ID, "MODEL")
	if profile.ID == llm.ProfileCustom {
		baseURL = env(profile.ID, "URL")
	}
	if baseURL == "" || rawKey == "" && profile.NeedsKey {
		t.Skip("no key or address for this profile")
	}
	if model == "" && len(profile.Suggested) > 0 {
		model = profile.Suggested[0].ID
	}
	require.NotEmpty(t, model, "set the _MODEL variable")

	var key secrets.Key
	if rawKey != "" {
		var err error
		key, err = secrets.NewKey(rawKey)
		require.NoError(t, err)
	}
	noKey := func(err error) {
		t.Helper()
		var failed *llm.Error
		if rawKey != "" && err != nil {
			assert.NotContains(t, err.Error(), rawKey)
			if errors.As(err, &failed) {
				assert.NotContains(t, failed.Detail(), rawKey)
			}
		}
	}
	// explain adds the provider's words, which have no key in them.
	explain := func(err error) string {
		var failed *llm.Error
		if errors.As(err, &failed) {
			return failed.Detail()
		}
		return ""
	}
	connect := func(key secrets.Key) llm.Provider {
		p, err := providers.New(llm.Endpoint{Profile: profile, BaseURL: baseURL, Key: key})
		require.NoError(t, err)
		return p
	}
	provider := connect(key)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	models, err := provider.Models(ctx)
	noKey(err)
	require.NoError(t, err, explain(err))
	listed := map[string]bool{}
	for _, m := range models {
		listed[m.ID] = true
	}
	for _, s := range profile.Suggested {
		assert.True(t, listed[s.ID], "suggested model %s is not listed", s.ID)
	}

	probe, err := llm.Test(ctx, provider, model, profile.Dialect,
		func(context.Context, int64, int64) (llm.Reservation, error) { return free{t}, nil })
	noKey(err)
	require.NoError(t, err, explain(err))
	t.Logf("dialect %+v, %d tokens a picture, %.1f s", probe.Dialect, probe.PictureTokens, probe.Seconds)

	// ask sends a request and checks what the budget relies on.
	ask := func(req llm.Request) llm.Response {
		req.Model, req.Dialect = model, probe.Dialect
		resp, err := provider.Complete(ctx, req)
		noKey(err)
		require.NoError(t, err, explain(err))
		require.True(t, resp.Usage.Known, "the answer told no usage")
		t.Logf("%s: %q, %d in, %d out", req.Name, resp.Finish, resp.Usage.Input, resp.Usage.Output)
		assert.LessOrEqual(t, resp.Usage.Output, int64(req.MaxOutput), "billed output is above MaxOutput")
		bound := probe.PictureTokens*int64(len(req.Pictures))*5/4 +
			int64(len(req.System)+len(req.Text)+len(req.Schema)) + 2*messageOverhead
		assert.LessOrEqual(t, resp.Usage.Input, bound, "billed input is above the bound that is held")
		return resp
	}

	for n := 1; n <= 3; n++ {
		resp := ask(llm.Request{
			System: "You describe pictures. Answer with JSON only.",
			Text:   `Describe the picture and rate its composition: {"description": "", "score": 0}`,
			Name:   "describe", Schema: describeSchema, Pictures: [][]byte{picture(t, n)}, MaxOutput: maxOutput,
		})
		assert.Equal(t, llm.FinishDone, resp.Finish)
		var out struct{ Description string }
		assert.NoError(t, decode(resp.Text, &out))
		assert.NotEmpty(t, out.Description)
	}
	for n := range 3 {
		resp := ask(llm.Request{
			System: "You rank pictures. Answer with JSON only.",
			Text:   `Order pictures 1 to 3 by composition, best first: {"order": []}`,
			Name:   "rank", Schema: rankSchema, MaxOutput: maxOutput,
			Pictures: [][]byte{picture(t, 1+n%3), picture(t, 1+(n+1)%3), picture(t, 1+(n+2)%3)},
		})
		assert.Equal(t, llm.FinishDone, resp.Finish)
		var out struct{ Order []int }
		assert.NoError(t, decode(resp.Text, &out))
		assert.Len(t, out.Order, 3)
	}

	// Without this a hold is no upper bound: thinking must count within the limit.
	ask(llm.Request{
		System: "You write at length. Answer with JSON only.",
		Text:   `Think carefully, then tell a story of 2000 words about the picture: {"description": "", "score": 0}`,
		Name:   "limit", Schema: describeSchema, Pictures: [][]byte{picture(t, 1)}, MaxOutput: smallOutput,
	})

	question := llm.Request{Model: model, Text: "Say ok.", Name: "ok", Schema: describeSchema, MaxOutput: smallOutput, Dialect: probe.Dialect}
	if rawKey != "" {
		wrong, err := secrets.NewKey("wrong-" + strings.Repeat("0", 32))
		require.NoError(t, err)
		_, err = connect(wrong).Complete(ctx, question)
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		// Some providers answer 400 to a wrong key.
		assert.Contains(t, []llm.Kind{llm.Auth, llm.BadRequest}, failed.Kind, "wrong key: %v", err)
		t.Logf("a wrong key: %v", err)
	}
	question.Model = "cullsnap-no-such-model"
	_, err = provider.Complete(ctx, question)
	noKey(err)
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Contains(t, []llm.Kind{llm.NoModel, llm.BadRequest}, failed.Kind, "wrong model: %v", err)
	t.Logf("a wrong model: %v", err)

	if !t.Failed() {
		t.Logf(`passed: set "tested" of %q in llm/profiles.json to %s`, profile.ID, time.Now().Format(time.DateOnly))
	}
}

// decode reads the first JSON object of an answer.
func decode(text string, into any) error {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return errors.New("no JSON object")
	}
	return json.NewDecoder(strings.NewReader(text[start:])).Decode(into)
}
