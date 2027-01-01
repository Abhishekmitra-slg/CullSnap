package conformance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// maxRequest bounds one request of an agent to the stand-in model.
const maxRequest = 32 << 20

// call is one tool call the stand-in model makes: the first offered or named
// tool whose name contains Tool, with Args. Script is a Codex program instead.
type call struct {
	Tool   string
	Args   map[string]any
	Script string
}

// model is a stand-in for the services of the three makers of agents. It speaks
// as much of Anthropic's messages, Google's generateContent and OpenAI's
// responses as the agents need to be led into a tool call, and keeps what they
// send.
type model struct {
	// marker is a part of the name of CullSnap's tool; only a request that
	// offers it is the agent's main one.
	marker string

	mu      sync.Mutex
	next    []call
	seen    strings.Builder
	offered []string
	turns   int
	// failures are what the stand-in could not read or do.
	failures []string
}

func newModel(marker string) *model { return &model{marker: marker} }

// plan sets the calls that the model makes next.
func (m *model) plan(calls ...call) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next = calls
}

// fail records that the stand-in could not do its part.
func (m *model) fail(what string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.failures, what) {
		m.failures = append(m.failures, what)
	}
}

// planned reports whether every planned call was made, and forgets the rest.
func (m *model) planned() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	done := len(m.next) == 0
	m.next = nil
	return done
}

// count is how many requests the agents have made.
func (m *model) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turns
}

// heard returns everything the agents sent, and the names of the tools they
// offered the model.
func (m *model) heard() (string, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seen.String(), slices.Clone(m.offered)
}

// request is what of an agent's request names tools. Each offer is kept as it
// is, because the makers' own tools often have no name.
type request struct {
	Tools []map[string]json.RawMessage `json:"tools"`
	Input []struct {
		Type  string                       `json:"type"`
		Tools []map[string]json.RawMessage `json:"tools"`
	} `json:"input"`
}

// nameless stands for an offer that says neither a name nor a type.
const nameless = "a tool without name or type"

func text(offer map[string]json.RawMessage, key string) string {
	var value string
	if json.Unmarshal(offer[key], &value) != nil {
		return ""
	}
	return value
}

// named adds the names of what an offer holds: a tool by its name, one of the
// maker's own by its type, Codex's namespaces as their tools, and Gemini's
// object as its functions and each other key, such as googleSearch.
func named(names []string, prefix string, offer map[string]json.RawMessage) []string {
	list := func(key string) ([]map[string]json.RawMessage, bool) {
		var offers []map[string]json.RawMessage
		raw, ok := offer[key]
		return offers, ok && json.Unmarshal(raw, &offers) == nil
	}
	name := text(offer, "name")
	if tools, ok := list("tools"); ok {
		for _, tool := range tools {
			names = named(names, prefix+name+".", tool)
		}
		return names
	}
	if functions, ok := list("functionDeclarations"); ok {
		for _, function := range functions {
			names = named(names, prefix, function)
		}
		for key := range offer {
			if key != "functionDeclarations" {
				names = append(names, prefix+key)
			}
		}
		return names
	}
	switch kind := text(offer, "type"); {
	case name != "":
		return append(names, prefix+name)
	case kind != "":
		return append(names, prefix+kind)
	}
	// Gemini's own tools: an object such as {"googleSearch": {}}.
	for key := range offer {
		names = append(names, prefix+key)
	}
	if len(offer) == 0 {
		names = append(names, prefix+nameless)
	}
	return names
}

func (r request) names() []string {
	var names []string
	for _, offer := range r.Tools {
		names = named(names, "", offer)
	}
	for _, item := range r.Input {
		for _, offer := range item.Tools {
			names = named(names, "", offer)
		}
	}
	return names
}

// take notes a request and returns the call to answer it with, if any.
func (m *model) take(body []byte, main func(request, []string) bool) (call, bool, int) {
	var r request
	// A body that is not understood is still kept: the checks read the text.
	_ = json.Unmarshal(body, &r)
	names := r.names()

	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen.Write(body)
	m.seen.WriteByte('\n')
	for _, name := range names {
		if !slices.Contains(m.offered, name) {
			m.offered = append(m.offered, name)
		}
	}
	m.turns++
	if !main(r, names) || len(m.next) == 0 {
		return call{}, false, m.turns
	}
	c := m.next[0]
	m.next = m.next[1:]
	// The agent's own name for the tool, if it offers one that fits.
	if i := slices.IndexFunc(names, func(n string) bool { return strings.Contains(n, c.Tool) }); i >= 0 && c.Tool != "" {
		c.Tool = names[i]
	}
	return c, true, m.turns
}

func (m *model) offersOurs(_ request, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, m.marker) })
}

// failed returns what the stand-in could not do.
func (m *model) failed() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.failures)
}

func (m *model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A packed body would hide what it holds from every check.
	if encoding := r.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		m.fail("a request came packed as " + encoding)
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	// Codex first asks for a websocket. This answer makes it post at once
	// instead of trying again for several seconds.
	if r.Header.Get("Upgrade") != "" {
		http.Error(w, "no websocket here", http.StatusUpgradeRequired)
		return
	}
	path := r.URL.Path
	switch {
	case r.Method != http.MethodPost || strings.Contains(path, "count"):
		writeJSON(w, map[string]any{"models": []any{}, "data": []any{}, "input_tokens": 1, "totalTokens": 1})
	case strings.HasSuffix(path, "/messages"):
		m.anthropic(w, body)
	case strings.HasSuffix(path, "GenerateContent") || strings.HasSuffix(path, "generateContent"):
		m.gemini(w, body, strings.HasSuffix(path, "streamGenerateContent"))
	case strings.HasSuffix(path, "/responses"):
		m.responses(w, body)
	default:
		writeJSON(w, map[string]any{})
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// event writes one server-sent event.
func event(w io.Writer, name string, data map[string]any) {
	data["type"] = name
	encoded, err := json.Marshal(data)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, encoded)
}

func arguments(c call) map[string]any {
	if c.Args == nil {
		return map[string]any{}
	}
	return c.Args
}

func (m *model) anthropic(w http.ResponseWriter, body []byte) {
	c, ok, n := m.take(body, m.offersOurs)
	w.Header().Set("Content-Type", "text/event-stream")
	event(w, "message_start", map[string]any{"message": map[string]any{
		"id": fmt.Sprintf("m%d", n), "type": "message", "role": "assistant", "model": "stand-in",
		"content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
	}})
	reason := "end_turn"
	if ok {
		args, err := json.Marshal(arguments(c))
		if err != nil {
			return
		}
		reason = "tool_use"
		event(w, "content_block_start", map[string]any{"index": 0, "content_block": map[string]any{
			"type": "tool_use", "id": fmt.Sprintf("t%d", n), "name": c.Tool, "input": map[string]any{},
		}})
		event(w, "content_block_delta", map[string]any{"index": 0, "delta": map[string]any{
			"type": "input_json_delta", "partial_json": string(args),
		}})
	} else {
		event(w, "content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		event(w, "content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "done"}})
	}
	event(w, "content_block_stop", map[string]any{"index": 0})
	event(w, "message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": reason}, "usage": map[string]any{"output_tokens": 1},
	})
	event(w, "message_stop", map[string]any{})
}

func (m *model) gemini(w http.ResponseWriter, body []byte, stream bool) {
	c, ok, _ := m.take(body, m.offersOurs)
	part := map[string]any{"text": "done"}
	if ok {
		part = map[string]any{"functionCall": map[string]any{"name": c.Tool, "args": arguments(c)}}
	}
	answer := map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"role": "model", "parts": []any{part}},
			"finishReason": "STOP", "index": 0,
		}},
		"usageMetadata": map[string]any{"promptTokenCount": 1, "candidatesTokenCount": 1, "totalTokenCount": 2},
	}
	if !stream {
		writeJSON(w, answer)
		return
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
}

func (m *model) responses(w http.ResponseWriter, body []byte) {
	// Codex's main request is the one that brings its tools along as input.
	c, ok, n := m.take(body, func(r request, _ []string) bool {
		var tools, answered bool
		for _, item := range r.Input {
			tools = tools || item.Type == "additional_tools"
			answered = answered || strings.HasSuffix(item.Type, "_output")
		}
		return tools && !answered
	})
	id := fmt.Sprintf("r%d", n)
	item := map[string]any{
		"type": "message", "id": fmt.Sprintf("m%d", n), "role": "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": "done"}},
	}
	if ok {
		item = map[string]any{
			"type": "custom_tool_call", "id": fmt.Sprintf("ct%d", n), "call_id": fmt.Sprintf("c%d", n),
			"name": "exec", "input": c.Script, "status": "completed",
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	event(w, "response.created", map[string]any{"response": map[string]any{"id": id}})
	event(w, "response.output_item.done", map[string]any{"output_index": 0, "item": item})
	event(w, "response.completed", map[string]any{"response": map[string]any{
		"id": id, "output": []any{item},
		"usage": map[string]any{
			"input_tokens": 1, "output_tokens": 1, "total_tokens": 2,
			"input_tokens_details":  map[string]any{"cached_tokens": 0},
			"output_tokens_details": map[string]any{"reasoning_tokens": 0},
		},
	}})
}
