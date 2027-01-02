// Package llmtest is a fake provider for tests: a TLS server with HTTP/2 that speaks the
// OpenAI-compatible API, does what a test scripts and records what it got. It
// repeats the key in its error messages, as careless servers do.
package llmtest

import (
	"crypto/x509"
	"cullsnap/internal/llm"
	"cullsnap/internal/secrets"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Recorded is one request that the server got.
type Recorded struct {
	Method, Path string
	Header       http.Header
	Body         []byte
}

// Step is what the server does with one request.
type Step struct {
	serve func(w http.ResponseWriter, r *http.Request, s *Server)
}

// Server is the fake.
type Server struct {
	URL string // of the API's base, https://127.0.0.1:port/v1

	server *httptest.Server
	closed chan struct{}

	mu          sync.Mutex
	recorded    []Recorded
	completions []Step
	lists       []Step
	otherwise   Step
	list        Step
}

// New starts a server, which closes with the test. Without a script it answers
// every question with {} and lists one model, "test-model".
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		closed:    make(chan struct{}),
		otherwise: Answer("{}"),
		list:      Models(`{"id":"test-model"}`),
	}
	s.server = httptest.NewUnstartedServer(http.HandlerFunc(s.handle))
	s.server.EnableHTTP2 = true // as the providers speak
	s.server.StartTLS()
	s.URL = s.server.URL + "/v1"
	t.Cleanup(func() {
		close(s.closed)
		s.server.CloseClientConnections()
		s.server.Close()
	})
	return s
}

// RootCAs trusts the server's certificate.
func (s *Server) RootCAs() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(s.server.Certificate())
	return pool
}

// Endpoint returns an endpoint of this server with that profile, whose address it
// does not fix.
func (s *Server) Endpoint(profile llm.Profile, key secrets.Key) llm.Endpoint {
	profile.BaseURLFixed = false
	return llm.Endpoint{Profile: profile, BaseURL: s.URL, Key: key, RootCAs: s.RootCAs()}
}

// Script queues steps for the next questions.
func (s *Server) Script(steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completions = append(s.completions, steps...)
}

// ScriptModels queues steps for the next requests for the model list.
func (s *Server) ScriptModels(steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists = append(s.lists, steps...)
}

// Default replaces what happens to questions without a queued step.
func (s *Server) Default(step Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.otherwise = step
}

// Requests returns every request so far.
func (s *Server) Requests() []Recorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Recorded(nil), s.recorded...)
}

// Count is how many requests arrived.
func (s *Server) Count() int { return len(s.Requests()) }

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))

	s.mu.Lock()
	s.recorded = append(s.recorded, Recorded{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
	var step Step
	switch {
	case (strings.HasSuffix(r.URL.Path, "/chat/completions") || strings.HasSuffix(r.URL.Path, "/responses")) && r.Method == http.MethodPost:
		step = s.otherwise
		if len(s.completions) > 0 {
			step, s.completions = s.completions[0], s.completions[1:]
		}
	case strings.HasSuffix(r.URL.Path, "/models") && r.Method == http.MethodGet:
		step = s.list
		if len(s.lists) > 0 {
			step, s.lists = s.lists[0], s.lists[1:]
		}
	default:
		step = Error(http.StatusNotFound, "unknown_url", "")
	}
	s.mu.Unlock()

	step.serve(w, r, s)
}

// Key returns the key that a request carried.
func Key(h http.Header) string {
	if key := h.Get("api-key"); key != "" {
		return key
	}
	return strings.TrimPrefix(h.Get("Authorization"), "Bearer ")
}

func write(w http.ResponseWriter, status int, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func marshal(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// Raw answers with exactly this.
func Raw(status int, contentType, body string) Step {
	return Step{func(w http.ResponseWriter, _ *http.Request, _ *Server) { write(w, status, contentType, body) }}
}

// Completion is a successful answer.
type Completion struct {
	Text    string
	Refusal string
	Finish  string // "stop" if empty

	PromptTokens, CompletionTokens int64 // 100 and 10 if both are 0
	TotalTokens                    int64 // the sum of both if 0
	Cost                           string
	NoUsage                        bool

	Calls []ToolCall
	// Reasoning is OpenRouter's reasoning_details, a JSON value.
	Reasoning string
	// Thinking is DeepSeek's reasoning_content.
	Thinking string
	NoFinish bool // send no finish reason
}

// ToolCall is a call of a tool that the answer asks for.
type ToolCall struct {
	ID, Name, Arguments string
	Object              bool   // send the arguments as JSON instead of a string
	Extra               string // extra_content, a JSON value
}

// Answer answers with this text.
func Answer(text string) Step { return Complete(Completion{Text: text}) }

// Complete answers with c.
func Complete(c Completion) Step {
	if c.Finish == "" {
		c.Finish = "stop"
		if len(c.Calls) > 0 {
			c.Finish = "tool_calls"
		}
	}
	if c.PromptTokens == 0 && c.CompletionTokens == 0 {
		c.PromptTokens, c.CompletionTokens = 100, 10
	}
	if c.TotalTokens == 0 {
		c.TotalTokens = c.PromptTokens + c.CompletionTokens
	}
	msg := map[string]any{"role": "assistant", "content": c.Text}
	if c.Refusal != "" {
		msg["content"], msg["refusal"] = nil, c.Refusal
	}
	if len(c.Calls) > 0 {
		calls := make([]any, 0, len(c.Calls))
		for _, call := range c.Calls {
			var arguments any = call.Arguments
			if call.Object {
				arguments = json.RawMessage(call.Arguments)
			}
			entry := map[string]any{
				"id": call.ID, "type": "function",
				"function": map[string]any{"name": call.Name, "arguments": arguments},
			}
			if call.Extra != "" {
				entry["extra_content"] = json.RawMessage(call.Extra)
			}
			calls = append(calls, entry)
		}
		msg["tool_calls"] = calls
	}
	if c.Reasoning != "" {
		msg["reasoning_details"] = json.RawMessage(c.Reasoning)
	}
	if c.Thinking != "" {
		msg["reasoning_content"] = c.Thinking
	}
	choice := map[string]any{"index": 0, "message": msg, "finish_reason": c.Finish}
	if c.NoFinish {
		delete(choice, "finish_reason")
	}
	body := map[string]any{"choices": []any{choice}}
	if !c.NoUsage {
		usage := map[string]any{
			"prompt_tokens": c.PromptTokens, "completion_tokens": c.CompletionTokens, "total_tokens": c.TotalTokens,
		}
		if c.Cost != "" {
			usage["cost"] = json.Number(c.Cost)
		}
		body["usage"] = usage
	}
	return Raw(http.StatusOK, "application/json", marshal(body))
}

// Error answers with a status and an error object whose message repeats the key.
func Error(status int, code, param string) Step {
	return Step{func(w http.ResponseWriter, r *http.Request, _ *Server) {
		write(w, status, "application/json", errorBody(r, code, param))
	}}
}

func errorBody(r *http.Request, code, param string) string {
	return marshal(map[string]any{"error": map[string]any{
		"message": "Incorrect API key provided: " + Key(r.Header) + ". Check it.",
		"type":    "invalid_request_error", "code": code, "param": param,
	}})
}

// KeyEverywhere answers with a status and the key in every field of the error.
func KeyEverywhere(status int) Step {
	return Step{func(w http.ResponseWriter, r *http.Request, _ *Server) {
		key := Key(r.Header)
		w.Header().Set("Retry-After", key)
		w.Header().Set("Location", "https://elsewhere.invalid/?k="+key)
		write(w, status, "application/json", marshal(map[string]any{"error": map[string]any{
			"message": key, "type": key, "code": key, "param": key, "status": key,
		}}))
	}}
}

// RetryAfter answers 429 with that header, or without it if after is negative.
func RetryAfter(after int) Step {
	return Step{func(w http.ResponseWriter, r *http.Request, _ *Server) {
		if after >= 0 {
			w.Header().Set("Retry-After", strconv.Itoa(after))
		}
		write(w, http.StatusTooManyRequests, "application/json", errorBody(r, "rate_limit_exceeded", ""))
	}}
}

// ErrorInside answers 200 with an error object that repeats the key.
func ErrorInside() Step {
	return Step{func(w http.ResponseWriter, r *http.Request, _ *Server) {
		write(w, http.StatusOK, "application/json", errorBody(r, "server_error", ""))
	}}
}

// Redirect sends the request elsewhere, with a status of 307.
func Redirect(to string) Step {
	return Step{func(w http.ResponseWriter, _ *http.Request, _ *Server) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}}
}

// InvalidJSON answers 200 with something else than JSON.
func InvalidJSON() Step { return Raw(http.StatusOK, "application/json", "{not json") }

// CutOffJSON answers 200 with half an object.
func CutOffJSON() Step {
	return Raw(http.StatusOK, "application/json", `{"choices":[{"message":{"cont`)
}

// WrongContentType answers 200 with a web page.
func WrongContentType() Step { return Raw(http.StatusOK, "text/html", "<html>Welcome</html>") }

// Huge answers 200 with that many bytes.
func Huge(bytes int) Step {
	return Step{func(w http.ResponseWriter, _ *http.Request, _ *Server) {
		write(w, http.StatusOK, "application/json", strings.Repeat(" ", bytes))
	}}
}

// Delay waits before a step, unless the client goes away.
func Delay(d time.Duration, next Step) Step {
	return Step{func(w http.ResponseWriter, r *http.Request, s *Server) {
		select {
		case <-time.After(d):
			next.serve(w, r, s)
		case <-r.Context().Done():
		case <-s.closed:
		}
	}}
}

// Silence never answers.
func Silence() Step {
	return Step{func(_ http.ResponseWriter, r *http.Request, s *Server) {
		select {
		case <-r.Context().Done():
		case <-s.closed:
		}
	}}
}

// Drop closes the connection half-way through the answer.
func Drop() Step {
	return Step{func(w http.ResponseWriter, _ *http.Request, _ *Server) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"choices":[`)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		panic(http.ErrAbortHandler)
	}}
}

// Models answers with a list of these JSON objects.
func Models(entries ...string) Step {
	return Raw(http.StatusOK, "application/json", `{"object":"list","data":[`+strings.Join(entries, ",")+`]}`)
}
