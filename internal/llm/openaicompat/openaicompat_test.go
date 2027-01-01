package openaicompat_test

import (
	"bytes"
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/openaicompat"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/logger"
	"cullsnap/internal/secrets"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "write the golden files")

// marker is the test key: distinctive, so that it can be searched for.
const marker = "sk-MARKER9f8e7d6c5b4a3210ZyXwVuTsRq"

func key(t *testing.T) secrets.Key {
	t.Helper()
	k, err := secrets.NewKey(marker)
	require.NoError(t, err)
	return k
}

func profile(t *testing.T, id string) llm.Profile {
	t.Helper()
	p, ok := llm.ProfileByID(id)
	require.True(t, ok, id)
	return p
}

func provider(t *testing.T, s *llmtest.Server, p llm.Profile) llm.Provider {
	t.Helper()
	out, err := providers.New(s.Endpoint(p, key(t)))
	require.NoError(t, err)
	return out
}

func request(p llm.Profile) llm.Request {
	return llm.Request{
		Model: "test-model", System: "system text", Text: "user text", Pictures: [][]byte{[]byte("jpeg-1"), []byte("jpeg-2")},
		Schema: json.RawMessage(`{"type":"object"}`), Name: "photo_score", MaxOutput: 4096, Dialect: p.Dialect,
	}
}

// The whole body of a request of each profile.
func TestRequestGolden(t *testing.T) {
	for _, p := range llm.Profiles() {
		if p.Adapter != openaicompat.Adapter {
			continue
		}
		t.Run(p.ID, func(t *testing.T) {
			s := llmtest.New(t)
			_, err := provider(t, s, p).Complete(context.Background(), request(p))
			require.NoError(t, err)
			sent := s.Requests()[0]
			assert.Equal(t, "/v1/chat/completions", sent.Path)
			assert.Equal(t, "Bearer "+marker, sent.Header.Get("Authorization"))
			assert.Equal(t, "CullSnap", sent.Header.Get("User-Agent"))
			assert.Empty(t, sent.Header.Get("HTTP-Referer"))
			assert.Empty(t, sent.Header.Get("X-Title"))

			var pretty bytes.Buffer
			require.NoError(t, json.Indent(&pretty, sent.Body, "", "  "))
			pretty.WriteByte('\n')
			path := "testdata/request_" + p.ID + ".json"
			if *update {
				require.NoError(t, os.MkdirAll("testdata", 0o755))
				require.NoError(t, os.WriteFile(path, pretty.Bytes(), 0o600))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			// A checkout on Windows may have turned the line ends.
			assert.Equal(t, strings.ReplaceAll(string(want), "\r\n", "\n"), pretty.String())
		})
	}
}

func TestRequestDialects(t *testing.T) {
	s := llmtest.New(t)
	p := profile(t, llm.ProfileCustom)
	p.Auth, p.PictureForm = llm.AuthAPIKey, llm.PictureString
	p.Body = map[string]any{"model": "other", "messages": "none", "extra": true, "reasoning_effort": "high"}
	prov := provider(t, s, p)

	for _, mode := range []llm.AnswerMode{llm.AnswerJSON, llm.AnswerText} {
		req := request(p)
		req.System = ""
		req.Dialect = llm.Dialect{Answer: mode, MaxTokens: llm.MaxCompletionTokens}
		_, err := prov.Complete(context.Background(), req)
		require.NoError(t, err)
	}
	sent := s.Requests()
	assert.Equal(t, marker, sent[0].Header.Get("api-key"))
	assert.Empty(t, sent[0].Header.Get("Authorization"))

	var first, second map[string]any
	require.NoError(t, json.Unmarshal(sent[0].Body, &first))
	require.NoError(t, json.Unmarshal(sent[1].Body, &second))
	assert.Equal(t, "test-model", first["model"])
	assert.Equal(t, true, first["extra"])
	assert.NotContains(t, first, "reasoning_effort")
	assert.NotContains(t, first, "max_tokens")
	assert.EqualValues(t, 4096, first["max_completion_tokens"])
	assert.Equal(t, map[string]any{"type": "json_object"}, first["response_format"])
	assert.NotContains(t, second, "response_format")
	assert.Len(t, first["messages"], 1)
	assert.Contains(t, string(sent[0].Body), `"image_url":"data:image/jpeg;base64,`)

	bad := request(p)
	bad.Dialect.MaxTokens = "limit"
	_, err := prov.Complete(context.Background(), bad)
	assert.Error(t, err)
	assert.Len(t, s.Requests(), 2)
}

func TestAnswers(t *testing.T) {
	known := llm.Usage{Input: 100, Output: 10, Known: true}
	tests := []struct {
		name   string
		step   llmtest.Step
		finish llm.Finish
		text   string
		usage  llm.Usage
		kind   llm.Kind
	}{
		{name: "done", step: llmtest.Answer("hello"), finish: llm.FinishDone, text: "hello", usage: known},
		{name: "cut off", step: llmtest.Complete(llmtest.Completion{Text: "{", Finish: "length"}), finish: llm.FinishLength, text: "{", usage: known},
		{name: "refused", step: llmtest.Complete(llmtest.Completion{Refusal: "no"}), finish: llm.FinishRefused, usage: known},
		{name: "filtered", step: llmtest.Complete(llmtest.Completion{Finish: "content_filter"}), finish: llm.FinishRefused, usage: known},
		{name: "no usage", step: llmtest.Complete(llmtest.Completion{Text: "a", NoUsage: true}), finish: llm.FinishDone, text: "a"},
		{
			name: "thinking only in the total", step: llmtest.Complete(llmtest.Completion{PromptTokens: 100, CompletionTokens: 10, TotalTokens: 500}),
			finish: llm.FinishDone, usage: llm.Usage{Input: 100, Output: 400, Known: true},
		},
		{name: "error finish", step: llmtest.Complete(llmtest.Completion{Finish: "error"}), kind: llm.BadAnswer, usage: known},
		{name: "error inside", step: llmtest.ErrorInside(), kind: llm.BadAnswer},
		{name: "error in choice", step: llmtest.Raw(200, "application/json", `{"choices":[{"error":{"code":502,"message":"x"}}]}`), kind: llm.BadAnswer},
		{name: "no choices", step: llmtest.Raw(200, "application/json", `{"choices":[]}`), kind: llm.BadAnswer},
		{name: "invalid", step: llmtest.InvalidJSON(), kind: llm.BadAnswer},
		{name: "cut JSON", step: llmtest.CutOffJSON(), kind: llm.BadAnswer},
		{name: "web page", step: llmtest.WrongContentType(), kind: llm.BadAnswer},
		{name: "20 MB", step: llmtest.Huge(20 << 20), kind: llm.BadAnswer},
		{name: "another success", step: llmtest.Raw(201, "application/json", `{}`), kind: llm.BadAnswer},
	}
	p := profile(t, llm.ProfileCustom)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(tt.step)
			resp, err := provider(t, s, p).Complete(context.Background(), request(p))
			assert.Equal(t, tt.usage, resp.Usage)
			assert.Equal(t, 1, s.Count(), "a provider never retries")
			if tt.kind == 0 {
				require.NoError(t, err)
				assert.Equal(t, tt.finish, resp.Finish)
				assert.Equal(t, tt.text, resp.Text)
				return
			}
			var failed *llm.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, tt.kind, failed.Kind)
			assert.Equal(t, llm.BilledMaybe, failed.Billed)
		})
	}
}

func TestErrorTable(t *testing.T) {
	tests := []struct {
		status     int
		code       string
		kind       llm.Kind
		retryAfter time.Duration
	}{
		{status: 400, kind: llm.BadRequest},
		{status: 401, kind: llm.Auth},
		{status: 402, kind: llm.NoCredit},
		{status: 403, kind: llm.Auth},
		{status: 404, kind: llm.NoModel},
		{status: 409, kind: llm.BadRequest},
		{status: 413, kind: llm.TooLarge},
		{status: 418, kind: llm.BadRequest},
		{status: 422, kind: llm.BadRequest},
		{status: 429, kind: llm.RateLimit},
		{status: 429, code: "insufficient_quota", kind: llm.NoCredit},
		{status: 400, code: "billing_error", kind: llm.NoCredit},
		{status: 500, kind: llm.Unavailable},
		{status: 501, kind: llm.Unavailable},
		{status: 502, kind: llm.Unavailable},
		{status: 503, kind: llm.Unavailable},
		{status: 504, kind: llm.Unavailable},
		{status: 529, kind: llm.Unavailable},
	}
	p := profile(t, llm.ProfileCustom)
	for _, tt := range tests {
		s := llmtest.New(t)
		s.Script(llmtest.Error(tt.status, tt.code, "response_format"))
		_, err := provider(t, s, p).Complete(context.Background(), request(p))
		var failed *llm.Error
		require.ErrorAs(t, err, &failed, tt.status)
		assert.Equal(t, tt.kind, failed.Kind, "%d %s", tt.status, tt.code)
		billed := llm.BilledNo
		// A gateway that gave up leaves open whether the model ran.
		if tt.status == 504 {
			billed = llm.BilledMaybe
		}
		assert.Equal(t, billed, failed.Billed, tt.status)
		assert.Equal(t, tt.status, failed.Status)
		assert.Equal(t, "response_format", failed.Param)
		assert.Contains(t, failed.Detail(), "Incorrect API key provided: [key]")
	}

	s := llmtest.New(t)
	s.Script(llmtest.RetryAfter(7), llmtest.RetryAfter(-1))
	for _, want := range []time.Duration{7 * time.Second, 0} {
		_, err := provider(t, s, p).Complete(context.Background(), request(p))
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, want, failed.RetryAfter)
		assert.Equal(t, "rate_limit_exceeded", failed.Code)
	}
}

func TestErrorShapes(t *testing.T) {
	tests := []struct{ body, code, detail string }{
		{`[{"error":{"code":400,"message":"bad","status":"INVALID_ARGUMENT"}}]`, "INVALID_ARGUMENT", "bad"},
		{`{"error":{"code":429,"message":"slow"}}`, "429", "slow"},
		{`{"error":"plain words"}`, "", "plain words"},
		{`{"object":"error","message":"top","type":"invalid_request"}`, "invalid_request", "top"},
		{`{"error":{"type":"insufficient_quota","code":"x","message":"m"}}`, "insufficient_quota", "m"},
		{`<html>`, "", ""},
		{`[]`, "", ""},
	}
	p := profile(t, llm.ProfileCustom)
	for _, tt := range tests {
		s := llmtest.New(t)
		s.Script(llmtest.Raw(400, "application/json", tt.body))
		_, err := provider(t, s, p).Complete(context.Background(), request(p))
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, tt.code, failed.Code, tt.body)
		assert.Equal(t, tt.detail, failed.Detail(), tt.body)
	}
}

// R2: whatever the server does with the key, it appears in no log line, error,
// printed form, detail, answer or model.
func TestKeyAppearsNowhere(t *testing.T) {
	var log bytes.Buffer
	before := logger.Log
	logger.Log = slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { logger.Log = before }()

	echo := "the key is " + marker + " or " + marker[5:25] + " or sk-ab********wxyz"
	var seen strings.Builder
	record := func(v ...any) {
		for _, x := range v {
			fmt.Fprintf(&seen, "%v %+v %#v %s\n", x, x, x, x)
			if data, err := json.Marshal(x); err == nil {
				seen.Write(data)
			}
			slog.New(slog.NewJSONHandler(&seen, nil)).Info("x", "v", x)
		}
	}

	steps := []llmtest.Step{
		llmtest.KeyEverywhere(400), llmtest.KeyEverywhere(401), llmtest.KeyEverywhere(429),
		llmtest.KeyEverywhere(500), llmtest.KeyEverywhere(307), llmtest.KeyEverywhere(200),
		llmtest.Error(401, "invalid_api_key", ""), llmtest.ErrorInside(), llmtest.Redirect("http://[::1/" + marker),
		llmtest.Raw(200, "application/json", marker), llmtest.Raw(200, "application/json", `{"usage":"`+marker+`"}`),
		llmtest.Raw(400, "text/plain", echo), llmtest.Raw(400, "application/json", `{"error":{"message":"`+echo+`"}}`),
		llmtest.Answer("the key is " + marker), llmtest.Drop(),
		llmtest.Raw(200, "application/json", `{"error":{"code":"`+marker[:12]+`","param":"`+marker[20:]+`"}}`),
	}
	for _, p := range llm.Profiles() {
		s := llmtest.New(t)
		s.Script(steps...)
		prov := provider(t, s, p)
		for range steps {
			resp, err := prov.Complete(context.Background(), request(p))
			record(resp, err)
			var failed *llm.Error
			if assert.ObjectsAreEqual(nil, err) {
				continue
			}
			require.ErrorAs(t, err, &failed)
			record(failed, *failed, failed.Detail(), failed.Code, failed.Param)
		}
		s.ScriptModels(
			llmtest.KeyEverywhere(401),
			llmtest.Models(`{"id":"`+marker+`"}`, `{"id":"ok","name":"`+marker+`"}`),
			llmtest.Raw(200, "application/json", marker),
		)
		for range 3 {
			models, err := prov.Models(context.Background())
			record(models, err)
		}
		record(s.Endpoint(p, key(t)), prov)
	}

	all := log.String() + seen.String()
	require.NotEmpty(t, log.String())
	encoded := base64.StdEncoding.EncodeToString([]byte(marker))
	for _, secret := range []string{marker, encoded[:20], marker[3:20], marker[len(marker)-12:]} {
		assert.NotContains(t, all, secret)
	}
	assert.NotContains(t, all, "sk-ab")
	assert.NotContains(t, log.String(), "127.0.0.1", "no host in the log")
}

func TestModels(t *testing.T) {
	s := llmtest.New(t)
	s.ScriptModels(llmtest.Models(
		`{"id":"b","name":"B","architecture":{"input_modalities":["text","image"]},"pricing":{"prompt":"0.0000001","completion":"0.0000005"}}`,
		`{"id":"a","architecture":{"input_modalities":["text"]},"pricing":{"prompt":"-1","completion":"-1"}}`,
		`{"id":"models/c","pricing":{"prompt":"0","completion":"0","request":"0"}}`,
		`{"id":"d","pricing":{"prompt":"0.0000000001","completion":"1e-6","image":"0.001"}}`,
		`{"id":"b"}`, `{"id":""}`,
	))
	p := profile(t, "gemini")
	got, err := provider(t, s, p).Models(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []llm.Model{
		{ID: "a", Name: "a", Pictures: llm.TriNo},
		{ID: "b", Name: "B", Pictures: llm.TriYes, Price: budget.Price{Input: 100, Output: 500, Known: true}},
		{ID: "c", Name: "c", Price: budget.Price{Known: true}},
		{ID: "d", Name: "d"},
	}, got)
	assert.Equal(t, "/v1/models", s.Requests()[0].Path)

	s.ScriptModels(llmtest.Raw(200, "application/json", `{}`), llmtest.Error(http.StatusUnauthorized, "", ""))
	for _, kind := range []llm.Kind{llm.BadAnswer, llm.Auth} {
		_, err := provider(t, s, p).Models(context.Background())
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, kind, failed.Kind)
		assert.Equal(t, llm.BilledNo, failed.Billed)
	}
}

func TestCustomServerWithoutModelList(t *testing.T) {
	custom := profile(t, llm.ProfileCustom)
	for _, tt := range []struct {
		status  int
		profile llm.Profile
		key     secrets.Key
		kind    llm.Kind
	}{
		{400, custom, secrets.Key{}, llm.NoModel},
		{405, custom, secrets.Key{}, llm.NoModel},
		{405, custom, key(t), llm.NoModel},
		{400, custom, key(t), llm.BadRequest},
		{401, custom, secrets.Key{}, llm.Auth},
		{400, profile(t, "gemini"), key(t), llm.BadRequest},
	} {
		s := llmtest.New(t)
		s.ScriptModels(llmtest.Error(tt.status, "", ""))
		p, err := providers.New(s.Endpoint(tt.profile, tt.key))
		require.NoError(t, err)
		_, err = p.Models(context.Background())
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, tt.kind, failed.Kind, "%d %s", tt.status, tt.profile.ID)
	}
}

func TestCostFromUsage(t *testing.T) {
	for _, tt := range []struct {
		profile string
		has     bool
	}{{"openrouter", true}, {"openai", false}} {
		s := llmtest.New(t)
		s.Script(llmtest.Complete(llmtest.Completion{Cost: "0.0000123"}))
		p := profile(t, tt.profile)
		resp, err := provider(t, s, p).Complete(context.Background(), request(p))
		require.NoError(t, err)
		assert.Equal(t, tt.has, resp.Usage.HasCost)
		if tt.has {
			assert.Equal(t, budget.Money(12300), resp.Usage.Cost)
		}
	}
}

func TestKeyAndAddress(t *testing.T) {
	// A profile that needs a key sends nothing without one.
	s := llmtest.New(t)
	p := profile(t, "openai")
	prov, err := providers.New(s.Endpoint(p, secrets.Key{}))
	require.NoError(t, err)
	_, err = prov.Complete(context.Background(), request(p))
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, llm.Auth, failed.Kind)
	assert.Zero(t, s.Count())

	// A fixed address can't be changed, so a key can't be led elsewhere.
	_, err = providers.New(llm.Endpoint{Profile: p, BaseURL: s.URL, Key: key(t)})
	assert.ErrorIs(t, err, providers.ErrFixedAddress)

	// A server without keys gets no header.
	s = llmtest.New(t)
	custom := profile(t, llm.ProfileCustom)
	prov, err = providers.New(s.Endpoint(custom, secrets.Key{}))
	require.NoError(t, err)
	_, err = prov.Complete(context.Background(), request(custom))
	require.NoError(t, err)
	assert.Empty(t, s.Requests()[0].Header.Get("Authorization"))

	custom.Auth = "basic"
	_, err = providers.New(s.Endpoint(custom, secrets.Key{}))
	assert.Error(t, err)
	custom.Adapter = "nothing"
	_, err = providers.New(s.Endpoint(custom, secrets.Key{}))
	assert.Error(t, err)
}
