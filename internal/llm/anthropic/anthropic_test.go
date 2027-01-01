package anthropic_test

import (
	"context"
	"crypto/x509"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/anthropic"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/secrets"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKey = "sk-ant-test-0123456789abcdefghij"

type seen struct {
	method, path, query string
	header              http.Header
	body                []byte
}

// fake answers each request with the next of its answers, and repeats the last.
type fake struct {
	mu       sync.Mutex
	statuses []int
	bodies   []string
	requests []seen
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), body})
	i := min(len(f.requests), len(f.bodies)) - 1
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.statuses[i])
	_, _ = io.WriteString(w, f.bodies[i])
}

func (f *fake) add(status int, body string) *fake {
	f.statuses, f.bodies = append(f.statuses, status), append(f.bodies, body)
	return f
}

func provider(t *testing.T, f *fake, key string) llm.Provider {
	t.Helper()
	server := httptest.NewTLSServer(f)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	profile, ok := llm.ProfileByID("anthropic")
	require.True(t, ok)
	profile.BaseURLFixed = false
	e := llm.Endpoint{Profile: profile, BaseURL: server.URL + "/v1", RootCAs: roots}
	if key != "" {
		k, err := secrets.NewKey(key)
		require.NoError(t, err)
		e.Key = k
	}
	p, err := providers.New(e)
	require.NoError(t, err)
	return p
}

func request() llm.Request {
	return llm.Request{
		Model: "claude-haiku-5-5", System: "be short", Text: "describe", Name: "photo_score",
		Pictures: [][]byte{[]byte("one"), []byte("two")}, Schema: json.RawMessage(`{"type":"object"}`),
		MaxOutput: 4096, Dialect: llm.Dialect{Answer: llm.AnswerSchema, MaxTokens: llm.MaxTokens, Effort: "low"},
	}
}

const done = `{"type":"message","content":[{"type":"thinking","thinking":""},{"type":"text","text":"first"},` +
	`{"type":"text","text":"{\"a\":1}"},{"type":"later_kind"}],"stop_reason":"end_turn",` +
	`"usage":{"input_tokens":1000,"cache_read_input_tokens":5,"output_tokens":40}}`

func TestComplete(t *testing.T) {
	f := (&fake{}).add(http.StatusOK, done)
	resp, err := provider(t, f, testKey).Complete(context.Background(), request())
	require.NoError(t, err)
	assert.Equal(t, llm.Response{
		Text: `{"a":1}`, Finish: llm.FinishDone, Usage: llm.Usage{Input: 1005, Output: 40, Known: true},
	}, resp)

	require.Len(t, f.requests, 1)
	got := f.requests[0]
	assert.Equal(t, http.MethodPost, got.method)
	assert.Equal(t, "/v1/messages", got.path)
	assert.Equal(t, testKey, got.header.Get("x-api-key"))
	assert.Equal(t, "2026-10-21", got.header.Get("anthropic-version"))
	assert.Empty(t, got.header.Get("Authorization"))
	picture := func(data string) string {
		return `{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` +
			base64.StdEncoding.EncodeToString([]byte(data)) + `"}}`
	}
	assert.JSONEq(t, `{"model":"claude-haiku-5-5","max_tokens":4096,"system":"be short",`+
		`"messages":[{"role":"user","content":[`+picture("one")+`,`+picture("two")+`,{"type":"text","text":"describe"}]}],`+
		`"output_config":{"effort":"low","format":{"type":"json_schema","schema":{"type":"object"}}}}`,
		string(got.body))
}

// Without a schema and an effort there is no output_config, and never a sampling
// field or a second model.
func TestPlainRequest(t *testing.T) {
	f := (&fake{}).add(http.StatusOK, done)
	req := request()
	req.System, req.Dialect = "", llm.Dialect{Answer: llm.AnswerJSON}
	_, err := provider(t, f, testKey).Complete(context.Background(), req)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(f.requests[0].body, &body))
	for _, field := range []string{"output_config", "system", "temperature", "top_p", "thinking", "fallbacks"} {
		assert.NotContains(t, body, field)
	}
}

func TestStopReasons(t *testing.T) {
	for reason, want := range map[string]llm.Finish{
		"end_turn":                      llm.FinishDone,
		"max_tokens":                    llm.FinishLength,
		"model_context_window_exceeded": llm.FinishLength,
		"refusal":                       llm.FinishRefused,
		"schema_enforcement_failed":     llm.FinishInvalid,
		"something_new":                 llm.FinishInvalid,
	} {
		f := (&fake{}).add(http.StatusOK,
			`{"content":[],"stop_reason":"`+reason+`","usage":{"input_tokens":10,"output_tokens":2}}`)
		resp, err := provider(t, f, testKey).Complete(context.Background(), request())
		require.NoError(t, err, reason)
		assert.Equal(t, want, resp.Finish, reason)
		assert.True(t, resp.Usage.Known, reason)
	}
}

func TestBadAnswers(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":       "<html>",
		"an error":       `{"type":"error","error":{"type":"api_error","message":"x"}}`,
		"no stop reason": `{"content":[{"type":"text","text":"x"}],"usage":{"input_tokens":10,"output_tokens":2}}`,
	} {
		f := (&fake{}).add(http.StatusOK, body)
		_, err := provider(t, f, testKey).Complete(context.Background(), request())
		var failed *llm.Error
		require.ErrorAs(t, err, &failed, name)
		assert.Equal(t, llm.BadAnswer, failed.Kind, name)
		assert.Equal(t, llm.BilledMaybe, failed.Billed, name)
	}
}

func TestErrors(t *testing.T) {
	for _, tt := range []struct {
		status int
		code   string
		want   llm.Kind
	}{
		{400, "invalid_request_error", llm.BadRequest},
		{401, "authentication_error", llm.Auth},
		{402, "billing_error", llm.NoCredit},
		{404, "not_found_error", llm.NoModel},
		{413, "request_too_large", llm.TooLarge},
		{429, "rate_limit_error", llm.RateLimit},
		{529, "overloaded_error", llm.Unavailable},
	} {
		f := (&fake{}).add(tt.status,
			`{"type":"error","error":{"type":"`+tt.code+`","message":"your key `+testKey+`"}}`)
		_, err := provider(t, f, testKey).Complete(context.Background(), request())
		var failed *llm.Error
		require.ErrorAs(t, err, &failed, tt.code)
		assert.Equal(t, tt.want, failed.Kind, tt.code)
		assert.Equal(t, tt.code, failed.Code)
		assert.Equal(t, llm.BilledNo, failed.Billed, tt.code)
		assert.NotContains(t, failed.Detail(), testKey, tt.code)
		assert.True(t, strings.HasPrefix(failed.Detail(), "your key "), failed.Detail())
	}
}

// The version of the API is no secret, so it stays in the provider's words.
func TestVersionIsNotRedacted(t *testing.T) {
	f := (&fake{}).add(400, `{"error":{"type":"invalid_request_error","message":"version 2026-10-21"}}`)
	_, err := provider(t, f, testKey).Complete(context.Background(), request())
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, "version 2026-10-21", failed.Detail())
}

func TestNoKeySendsNothing(t *testing.T) {
	f := (&fake{}).add(http.StatusOK, done)
	_, err := provider(t, f, "").Complete(context.Background(), request())
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, llm.Auth, failed.Kind)
	assert.Empty(t, f.requests)
}

func TestModels(t *testing.T) {
	f := (&fake{}).
		add(http.StatusOK, `{"data":[{"id":"claude-b","display_name":"Claude B","capabilities":{"image_input":{"supported":true}}},`+
			`{"id":"`+testKey+`"}],"has_more":true,"last_id":"claude-b"}`).
		add(http.StatusOK, `{"data":[{"id":"claude-a","capabilities":{"image_input":{"supported":false}}},`+
			`{"id":"claude-c","capabilities":null}],"has_more":false,"last_id":"claude-c"}`)
	models, err := provider(t, f, testKey).Models(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []llm.Model{
		{ID: "claude-a", Name: "claude-a", Pictures: llm.TriNo},
		{ID: "claude-b", Name: "Claude B", Pictures: llm.TriYes},
		{ID: "claude-c", Name: "claude-c"},
	}, models)
	require.Len(t, f.requests, 2)
	assert.Equal(t, "/v1/models", f.requests[0].path)
	assert.Equal(t, "limit=1000", f.requests[0].query)
	assert.Equal(t, "after_id=claude-b&limit=1000", f.requests[1].query)
}

// A list that always says there is more is not read for ever.
func TestModelPagesAreBounded(t *testing.T) {
	f := &fake{}
	for i := range 20 {
		id := "claude-" + string(rune('a'+i))
		f.add(http.StatusOK, `{"data":[{"id":"`+id+`"}],"has_more":true,"last_id":"`+id+`"}`)
	}
	models, err := provider(t, f, testKey).Models(context.Background())
	require.NoError(t, err)
	assert.Len(t, models, 10)
	assert.Len(t, f.requests, 10)
}

func TestNewRefusesAnotherWayToSendTheKey(t *testing.T) {
	profile, ok := llm.ProfileByID("anthropic")
	require.True(t, ok)
	profile.Auth = llm.AuthBearer
	_, err := anthropic.New(llm.Endpoint{Profile: profile, BaseURL: profile.BaseURL})
	assert.Error(t, err)
}

// A model that takes no effort, such as an older one, is found out by the
// connection test and asked without it.
func TestConnectionTestDropsTheEffort(t *testing.T) {
	f := (&fake{}).
		add(http.StatusOK, `{"data":[{"id":"claude-haiku-5-5"}],"has_more":false}`).
		add(400, `{"type":"error","error":{"type":"invalid_request_error","message":"effort is not supported"}}`).
		add(http.StatusOK, `{"content":[{"type":"text","text":"{\"leftShape\":\"circle\",\"leftColour\":\"red\",`+
			`\"rightShape\":\"square\",\"rightColour\":\"blue\"}"}],"stop_reason":"end_turn",`+
			`"usage":{"input_tokens":1500,"output_tokens":30}}`)
	profile, ok := llm.ProfileByID("anthropic")
	require.True(t, ok)
	probe, err := llm.Test(context.Background(), provider(t, f, testKey), "claude-haiku-5-5", profile.Dialect,
		func(context.Context, int64, int64) (llm.Reservation, error) { return free{}, nil })
	require.NoError(t, err)
	assert.Empty(t, probe.Dialect.Effort)
	assert.Equal(t, llm.AnswerSchema, probe.Dialect.Answer)
	assert.EqualValues(t, 1500, probe.PictureTokens)
}

type free struct{}

func (free) Settle(llm.Usage) error { return nil }
func (free) Release() error         { return nil }
func (free) Keep() error            { return nil }

// A workspace set to process in the US is billed a tenth more, so a request is
// held and counted with it unless the answer says "global".
func TestUSProcessingSurcharge(t *testing.T) {
	var profile llm.Profile
	for _, p := range llm.Profiles() {
		if p.ID == "anthropic" {
			profile = p
		}
	}
	price := llm.ResolvePrice(llm.Endpoint{Profile: profile, BaseURL: profile.BaseURL}, "claude-haiku-5-5",
		budget.Price{Input: 100, Output: 500, Known: true}, budget.Price{})
	require.Equal(t, 10, price.SurchargePercent)
	assert.Equal(t, budget.Money(121_000), price.Of(1000, 20).Cost, "the hold")

	for geo, want := range map[string]budget.Money{"global": 110_000, "us": 121_000, "": 121_000} {
		f := (&fake{}).add(http.StatusOK, `{"content":[],"stop_reason":"end_turn",`+
			`"usage":{"input_tokens":1000,"output_tokens":20,"inference_geo":"`+geo+`"}}`)
		resp, err := provider(t, f, testKey).Complete(context.Background(), request())
		require.NoError(t, err)
		assert.Equal(t, want, resp.Usage.BilledPrice(price.Price).Of(resp.Usage.Input, resp.Usage.Output).Cost, geo)
	}
}

// A used up spending cap is not a rate limit to wait out, and a request that ran
// out of time may still be billed.
func TestSpendCapAndTimeout(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   llm.Kind
		billed llm.Billed
	}{
		{
			name: "spend cap", status: 429, want: llm.NoCredit, billed: llm.BilledNo,
			body: `{"type":"error","error":{"type":"rate_limit_error","message":"x","details":{"error_code":"enforced_spend_limit_reached"}}}`,
		},
		{
			name: "gateway timeout", status: 504, want: llm.Unavailable, billed: llm.BilledMaybe,
			body: `{"type":"error","error":{"type":"timeout_error","message":"x"}}`,
		},
		{
			name: "server time limit", status: 500, want: llm.Unavailable, billed: llm.BilledMaybe,
			body: `{"type":"error","error":{"type":"timeout_error","message":"x"}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := (&fake{}).add(tt.status, tt.body)
			_, err := provider(t, f, testKey).Complete(context.Background(), request())
			var failed *llm.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, tt.want, failed.Kind)
			assert.Equal(t, tt.billed, failed.Billed)
		})
	}
}
