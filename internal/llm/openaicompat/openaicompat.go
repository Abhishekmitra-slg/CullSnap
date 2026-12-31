// Package openaicompat speaks the Chat Completions API of OpenAI, which many
// providers and local servers also speak.
package openaicompat

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Adapter is the name by which a profile asks for this package.
const Adapter = "openaicompat"

// Provider asks one endpoint.
type Provider struct{ client *llm.Client }

var _ llm.Provider = (*Provider)(nil)

// New returns the provider for e.
func New(e llm.Endpoint) (*Provider, error) {
	if a := e.Profile.Auth; a != llm.AuthBearer && a != llm.AuthAPIKey {
		return nil, fmt.Errorf("openaicompat: unknown way to send a key: %q", a)
	}
	client, err := llm.NewClient(e)
	if err != nil {
		return nil, err
	}
	return &Provider{client: client}, nil
}

// reserved are the fields that a profile's body can't set.
var reserved = []string{"model", "messages", "response_format", llm.MaxTokens, llm.MaxCompletionTokens, "reasoning_effort"}

type message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type part struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL any    `json:"image_url,omitempty"`
}

type imageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// body builds the JSON of a request.
func (p *Provider) body(req llm.Request) ([]byte, error) {
	profile := p.client.Endpoint().Profile
	d := req.Dialect
	if d.Answer == "" {
		d.Answer = profile.Dialect.Answer
	}
	if d.MaxTokens == "" {
		d.MaxTokens = profile.Dialect.MaxTokens
	}
	if d.MaxTokens != llm.MaxTokens && d.MaxTokens != llm.MaxCompletionTokens {
		return nil, fmt.Errorf("openaicompat: unknown output limit field %q", d.MaxTokens)
	}
	if req.Model == "" || req.MaxOutput <= 0 {
		return nil, errors.New("openaicompat: a request needs a model and an output limit")
	}

	content := make([]part, 0, len(req.Pictures)+1)
	for _, picture := range req.Pictures {
		url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(picture)
		var image any = imageURL{URL: url, Detail: profile.Detail}
		if profile.PictureForm == llm.PictureString {
			image = url
		}
		content = append(content, part{Type: "image_url", ImageURL: image})
	}
	content = append(content, part{Type: "text", Text: req.Text})

	var messages []message
	if req.System != "" {
		messages = append(messages, message{Role: "system", Content: req.System})
	}
	messages = append(messages, message{Role: "user", Content: content})

	out := map[string]any{}
	for name, value := range profile.Body {
		if !slices.Contains(reserved, name) {
			out[name] = value
		}
	}
	out["model"] = req.Model
	out["messages"] = messages
	out[d.MaxTokens] = req.MaxOutput
	if d.Effort != "" {
		out["reasoning_effort"] = d.Effort
	}
	switch d.Answer {
	case llm.AnswerSchema:
		out["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": req.Name, "strict": true, "schema": req.Schema},
		}
	case llm.AnswerJSON:
		out["response_format"] = map[string]any{"type": "json_object"}
	case llm.AnswerText:
	default:
		return nil, fmt.Errorf("openaicompat: unknown answer mode %q", d.Answer)
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, errors.New("openaicompat: the request can't be encoded")
	}
	return data, nil
}

// authorize adds the key, only for the endpoint's own host.
func (p *Provider) authorize(req *http.Request) error {
	e := p.client.Endpoint()
	if !e.SameOrigin(req.URL) {
		return errors.New("openaicompat: the request leads to another host")
	}
	switch {
	case e.Key.IsZero():
	case e.Profile.Auth == llm.AuthAPIKey:
		req.Header.Set("api-key", e.Key.Reveal())
	default:
		req.Header.Set("Authorization", "Bearer "+e.Key.Reveal())
	}
	return nil
}

func (p *Provider) do(ctx context.Context, call llm.Call) (*llm.Reply, error) {
	e := p.client.Endpoint()
	if e.Profile.NeedsKey && e.Key.IsZero() {
		return nil, &llm.Error{Kind: llm.Auth, Billed: llm.BilledNo}
	}
	call.Authorize = p.authorize
	call.ReadError = readError
	return p.client.Do(ctx, call)
}

type completion struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"message"`
		FinishReason string          `json:"finish_reason"`
		Error        json.RawMessage `json:"error"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     *int64          `json:"prompt_tokens"`
		CompletionTokens *int64          `json:"completion_tokens"`
		TotalTokens      int64           `json:"total_tokens"`
		Cost             json.RawMessage `json:"cost"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func (c *completion) usage(costInUsage bool) llm.Usage {
	u := c.Usage
	if u == nil || u.PromptTokens == nil || u.CompletionTokens == nil || *u.PromptTokens <= 0 || *u.CompletionTokens < 0 {
		return llm.Usage{}
	}
	out := llm.Usage{Input: *u.PromptTokens, Output: *u.CompletionTokens, Known: true}
	// Thinking that is counted in the total only is billed as output too.
	out.Output = max(out.Output, u.TotalTokens-out.Input)
	if costInUsage {
		if cost, ok := llm.ParseDollars(number(u.Cost)); ok {
			out.Cost, out.HasCost = cost, true
		}
	}
	return out
}

// Complete sends one request.
func (p *Provider) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	body, err := p.body(req)
	if err != nil {
		return llm.Response{}, err
	}
	reply, err := p.do(ctx, llm.Call{
		Method: http.MethodPost, Path: "/chat/completions", Body: body,
		Limit: llm.MaxAnswerBytes, Model: req.Model,
	})
	if err != nil {
		return llm.Response{}, err
	}

	var c completion
	if err := json.Unmarshal(reply.Body, &c); err != nil {
		// Not wrapped: it quotes what the server sent.
		return llm.Response{}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
	}
	out := llm.Response{Usage: c.usage(p.client.Endpoint().Profile.CostInUsage)}
	bad := func(raw []byte) (llm.Response, error) {
		var e llm.ProviderError
		if present(raw) {
			e = errorObject(raw)
		}
		return out, reply.Fail(llm.BadAnswer, llm.BilledMaybe, e)
	}
	if present(c.Error) {
		return bad(c.Error)
	}
	if len(c.Choices) == 0 {
		return bad(nil)
	}
	choice := c.Choices[0]
	if present(choice.Error) || choice.FinishReason == "error" {
		return bad(choice.Error)
	}
	if choice.Message.Content != nil {
		out.Text = reply.Scrub(*choice.Message.Content)
	}
	switch {
	case choice.Message.Refusal != nil && *choice.Message.Refusal != "", choice.FinishReason == "content_filter":
		out.Finish = llm.FinishRefused
	case choice.FinishReason == "length":
		out.Finish = llm.FinishLength
	default:
		out.Finish = llm.FinishDone
	}
	reply.Done(out.Usage)
	return out, nil
}

// present reports whether a JSON field was there and not null.
func present(raw []byte) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null"
}

// number returns the text of a JSON number, or of a string that holds one.
func number(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if unquoted, err := strconv.Unquote(s); err == nil {
		return unquoted
	}
	return s
}

// readError reads the shapes of error bodies: {"error":{…}}, the same inside a
// list, {"error":"…"} and the fields at the top.
func readError(data []byte) llm.ProviderError {
	var list []json.RawMessage
	if json.Unmarshal(data, &list) == nil {
		if len(list) == 0 {
			return llm.ProviderError{}
		}
		data = list[0]
	}
	var wrapped struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &wrapped) == nil && present(wrapped.Error) {
		return errorObject(wrapped.Error)
	}
	return errorObject(data)
}

func errorObject(raw []byte) llm.ProviderError {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return llm.ProviderError{Message: text}
	}
	var o struct {
		Code    json.RawMessage `json:"code"`
		Type    json.RawMessage `json:"type"`
		Status  json.RawMessage `json:"status"`
		Param   json.RawMessage `json:"param"`
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal(raw, &o) != nil {
		return llm.ProviderError{}
	}
	str := func(r json.RawMessage) string {
		var s string
		if json.Unmarshal(r, &s) != nil {
			return ""
		}
		return s
	}
	out := llm.ProviderError{Param: str(o.Param), Message: str(o.Message)}
	code, kind := str(o.Code), str(o.Type)
	for _, c := range []string{code, kind, str(o.Status)} {
		if out.Code == "" {
			out.Code = c
		}
	}
	// A numeric code says what the status says; it is better than nothing.
	if out.Code == "" && present(o.Code) {
		if n, err := strconv.Atoi(string(o.Code)); err == nil {
			out.Code = strconv.Itoa(n)
		}
	}
	// OpenAI names these in either field, and they change what an error means.
	for _, c := range []string{code, kind} {
		if c == "insufficient_quota" || c == "billing_error" {
			out.Code = c
		}
	}
	return out
}

type modelList struct {
	Data []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Architecture *struct {
			InputModalities []string `json:"input_modalities"`
		} `json:"architecture"`
		Pricing map[string]json.RawMessage `json:"pricing"`
	} `json:"data"`
}

// Models returns the provider's list, sorted by id.
func (p *Provider) Models(ctx context.Context) ([]llm.Model, error) {
	reply, err := p.do(ctx, llm.Call{Method: http.MethodGet, Path: "/models", Limit: llm.MaxModelListBytes})
	if err != nil {
		var failed *llm.Error
		// A server of the person's own may have no model list and say so with 405,
		// or with 400, which without a key can't mean that the key is refused.
		e := p.client.Endpoint()
		if errors.As(err, &failed) && e.Profile.ID == llm.ProfileCustom &&
			(failed.Status == http.StatusMethodNotAllowed || failed.Status == http.StatusBadRequest && e.Key.IsZero()) {
			failed.Kind = llm.NoModel
		}
		return nil, err
	}
	var list modelList
	if err := json.Unmarshal(reply.Body, &list); err != nil || list.Data == nil {
		return nil, reply.Fail(llm.BadAnswer, llm.BilledNo, llm.ProviderError{})
	}
	prefix := p.client.Endpoint().Profile.ModelPrefix
	models := make([]llm.Model, 0, len(list.Data))
	for _, m := range list.Data {
		id := strings.TrimPrefix(m.ID, prefix)
		// An entry that repeats the key is not shown.
		if id == "" || reply.Scrub(id) != id {
			continue
		}
		model := llm.Model{ID: id, Name: id, Price: listedPrice(m.Pricing)}
		if m.Name != "" && reply.Scrub(m.Name) == m.Name {
			model.Name = m.Name
		}
		if a := m.Architecture; a != nil && a.InputModalities != nil {
			model.Pictures = llm.TriNo
			if slices.Contains(a.InputModalities, "image") {
				model.Pictures = llm.TriYes
			}
		}
		models = append(models, model)
	}
	slices.SortFunc(models, func(a, b llm.Model) int { return strings.Compare(a.ID, b.ID) })
	models = slices.CompactFunc(models, func(a, b llm.Model) bool { return a.ID == b.ID })
	reply.Done(llm.Usage{})
	return models, nil
}

// listedPrice reads OpenRouter's prices: dollars per token, "-1" for none fixed.
// A model with a fee per request or per picture has a price that CullSnap can't
// count with, so it stays unknown.
func listedPrice(pricing map[string]json.RawMessage) budget.Price {
	in, inOK := llm.ParseDollars(number(pricing["prompt"]))
	out, outOK := llm.ParseDollars(number(pricing["completion"]))
	if !inOK || !outOK {
		return budget.Price{}
	}
	for _, extra := range []string{"request", "image"} {
		if raw, ok := pricing[extra]; ok {
			if fee, ok := llm.ParseDollars(number(raw)); !ok || fee != 0 {
				return budget.Price{}
			}
		}
	}
	return budget.Price{Input: in, Output: out, Known: true}
}
