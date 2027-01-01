// Package anthropic speaks Anthropic's Messages API.
//
// It is written against the HTTP API, not Anthropic's SDK, so that the key, the
// size limits, redirects and what may be logged stay under the one guarded
// transport of package llm, and a request is never sent again behind the back of
// the budget.
package anthropic

import (
	"context"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Adapter is the name by which a profile asks for this package.
const Adapter = "anthropic"

const (
	// version is the version of the API that the requests and answers here follow.
	version = "2026-10-21"
	// The model list is read in pages, and no more of them than this.
	maxModelPages = 10
	modelsPerPage = "1000"
)

// Provider asks one endpoint.
type Provider struct{ client *llm.Client }

var _ llm.Provider = (*Provider)(nil)

// New returns the provider for e.
func New(e llm.Endpoint) (*Provider, error) {
	if e.Profile.Auth != llm.AuthXAPIKey {
		return nil, fmt.Errorf("anthropic: unknown way to send a key: %q", e.Profile.Auth)
	}
	client, err := llm.NewClient(e)
	if err != nil {
		return nil, fmt.Errorf("failed to set up the connection to Anthropic: %w", err)
	}
	return &Provider{client: client}, nil
}

// reserved are the fields that a profile's body can't set.
var reserved = []string{"model", "messages", "system", "max_tokens", "output_config", "tools", "tool_choice", "stream"}

type source struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type block struct {
	Type   string  `json:"type"`
	Text   string  `json:"text,omitempty"`
	Source *source `json:"source,omitempty"`
}

type message struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

// body builds the JSON of a request. It sends no temperature or other sampling
// field, which this version of the API refuses, and no thinking field: the effort
// is the control. It names no second model for a refusal either, because the
// person agreed to one model and its price.
//
// The dialect's output limit field is not looked at: the API has one name for it.
func (p *Provider) body(req llm.Request) ([]byte, error) {
	profile := p.client.Endpoint().Profile
	d := req.Dialect
	if d.Answer == "" {
		d.Answer = profile.Dialect.Answer
	}
	if req.Model == "" || req.MaxOutput <= 0 {
		return nil, errors.New("anthropic: a request needs a model and an output limit")
	}

	content := make([]block, 0, len(req.Pictures)+1)
	for _, picture := range req.Pictures {
		content = append(content, block{Type: "image", Source: &source{
			Type: "base64", MediaType: "image/jpeg", Data: base64.StdEncoding.EncodeToString(picture),
		}})
	}
	content = append(content, block{Type: "text", Text: req.Text})

	out := map[string]any{}
	for name, value := range profile.Body {
		if !slices.Contains(reserved, name) {
			out[name] = value
		}
	}
	out["model"] = req.Model
	out["max_tokens"] = req.MaxOutput
	out["messages"] = []message{{Role: "user", Content: content}}
	if req.System != "" {
		out["system"] = req.System
	}

	config := map[string]any{}
	if d.Effort != "" {
		config["effort"] = d.Effort
	}
	switch d.Answer {
	case llm.AnswerSchema:
		config["format"] = map[string]any{"type": "json_schema", "schema": req.Schema}
	case llm.AnswerJSON, llm.AnswerText:
		// The API has no mode for JSON without a schema; the prompt asks for it.
	default:
		return nil, fmt.Errorf("anthropic: unknown answer mode %q", d.Answer)
	}
	if len(config) > 0 {
		out["output_config"] = config
	}
	data, err := json.Marshal(out)
	if err != nil {
		// Not wrapped: it can quote the request.
		return nil, errors.New("anthropic: the request can't be encoded")
	}
	return data, nil
}

// authorize adds the key, only for the endpoint's own host.
func (p *Provider) authorize(req *http.Request) error {
	e := p.client.Endpoint()
	if !e.SameOrigin(req.URL) {
		return errors.New("anthropic: the request leads to another host")
	}
	if !e.Key.IsZero() {
		req.Header.Set("x-api-key", e.Key.Reveal())
	}
	return nil
}

// do sends one call. Its error is the transport's *llm.Error, as it is, so that
// callers can decide by its kind.
func (p *Provider) do(ctx context.Context, call llm.Call) (*llm.Reply, error) {
	e := p.client.Endpoint()
	if e.Profile.NeedsKey && e.Key.IsZero() {
		return nil, &llm.Error{Kind: llm.Auth, Billed: llm.BilledNo}
	}
	call.Header = http.Header{"anthropic-version": {version}}
	call.Authorize = p.authorize
	call.ReadError = readError
	return p.client.Do(ctx, call)
}

type answer struct {
	Type    string `json:"type"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StopReason string `json:"stop_reason"`
	Usage      *struct {
		InputTokens         *int64 `json:"input_tokens"`
		CacheCreationTokens int64  `json:"cache_creation_input_tokens"`
		CacheReadTokens     int64  `json:"cache_read_input_tokens"`
		OutputTokens        *int64 `json:"output_tokens"`
		InferenceGeo        string `json:"inference_geo"`
	} `json:"usage"`
}

// usage counts tokens that were written to or read from a cache as input, so that
// none is left out. Output includes thinking.
func (a *answer) usage() llm.Usage {
	u := a.Usage
	if u == nil || u.InputTokens == nil || u.OutputTokens == nil {
		return llm.Usage{}
	}
	input := *u.InputTokens + max(u.CacheCreationTokens, 0) + max(u.CacheReadTokens, 0)
	if input <= 0 || *u.OutputTokens < 0 {
		return llm.Usage{}
	}
	// A workspace set to process in the US is billed a tenth more (the profile's
	// surcharge). Only an answer that says "global" rules that out.
	return llm.Usage{Input: input, Output: *u.OutputTokens, Known: true, AtListPrice: u.InferenceGeo == "global"}
}

// finish says how an answer ended. A reason that is not known is not taken for a
// whole answer.
func finish(stopReason string) llm.Finish {
	switch stopReason {
	case "end_turn", "stop_sequence":
		return llm.FinishDone
	case "max_tokens", "model_context_window_exceeded":
		return llm.FinishLength
	case "refusal":
		return llm.FinishRefused
	}
	return llm.FinishInvalid // includes schema_enforcement_failed
}

// Complete sends one request.
func (p *Provider) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	body, err := p.body(req)
	if err != nil {
		return llm.Response{}, err
	}
	reply, err := p.do(ctx, llm.Call{
		Method: http.MethodPost, Path: "/messages", Body: body,
		Limit: llm.MaxAnswerBytes, Model: req.Model,
	})
	if err != nil {
		return llm.Response{}, err
	}

	var a answer
	if err := json.Unmarshal(reply.Body, &a); err != nil {
		// Not wrapped: it quotes what the server sent.
		return llm.Response{}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
	}
	out := llm.Response{Usage: a.usage()}
	if a.Type == "error" || a.StopReason == "" {
		return out, reply.Fail(llm.BadAnswer, llm.BilledMaybe, readError(reply.Body))
	}
	// The answer is the last block of text; thinking and other blocks are skipped.
	for _, b := range slices.Backward(a.Content) {
		if b.Type == "text" {
			out.Text = reply.Scrub(b.Text)
			break
		}
	}
	out.Finish = finish(a.StopReason)
	reply.Done(out.Usage)
	return out, nil
}

// spendCap is the code of a 429 that no waiting mends.
const spendCap = "enforced_spend_limit_reached"

// readError reads {"type":"error","error":{"type":…,"message":…}}.
func readError(data []byte) llm.ProviderError {
	var body struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &body) != nil {
		return llm.ProviderError{}
	}
	code := body.Error.Type
	if body.Error.Details.ErrorCode == spendCap {
		code = spendCap
	}
	return llm.ProviderError{Code: code, Message: body.Error.Message}
}

type modelPage struct {
	Data []struct {
		ID           string `json:"id"`
		DisplayName  string `json:"display_name"`
		Capabilities *struct {
			ImageInput *struct {
				Supported bool `json:"supported"`
			} `json:"image_input"`
		} `json:"capabilities"`
	} `json:"data"`
	HasMore bool   `json:"has_more"`
	LastID  string `json:"last_id"`
}

// Models returns the provider's list, sorted by id.
func (p *Provider) Models(ctx context.Context) ([]llm.Model, error) {
	var models []llm.Model
	query := url.Values{"limit": {modelsPerPage}}
	for range maxModelPages {
		reply, err := p.do(ctx, llm.Call{
			Method: http.MethodGet, Path: "/models?" + query.Encode(), Limit: llm.MaxModelListBytes,
		})
		if err != nil {
			return nil, err
		}
		var page modelPage
		if err := json.Unmarshal(reply.Body, &page); err != nil || page.Data == nil {
			return nil, reply.Fail(llm.BadAnswer, llm.BilledNo, llm.ProviderError{})
		}
		for _, m := range page.Data {
			// An entry that repeats the key is not shown.
			if m.ID == "" || reply.Scrub(m.ID) != m.ID {
				continue
			}
			model := llm.Model{ID: m.ID, Name: m.ID}
			if name := strings.TrimSpace(m.DisplayName); name != "" && reply.Scrub(name) == name {
				model.Name = name
			}
			if c := m.Capabilities; c != nil && c.ImageInput != nil {
				model.Pictures = llm.TriNo
				if c.ImageInput.Supported {
					model.Pictures = llm.TriYes
				}
			}
			models = append(models, model)
		}
		reply.Done(llm.Usage{})
		if !page.HasMore || page.LastID == "" || page.LastID == query.Get("after_id") {
			break
		}
		query.Set("after_id", page.LastID)
	}
	slices.SortFunc(models, func(a, b llm.Model) int { return strings.Compare(a.ID, b.ID) })
	return slices.CompactFunc(models, func(a, b llm.Model) bool { return a.ID == b.ID }), nil
}
