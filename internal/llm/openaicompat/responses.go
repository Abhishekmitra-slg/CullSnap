package openaicompat

import (
	"context"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Responses holds conversations over OpenAI's Responses API, because its newer
// models take no tools over Chat Completions. Everything else, the description
// of photos included, stays with Provider. Nothing is kept by OpenAI between two
// requests: each one carries the whole conversation.
type Responses struct{ *Provider }

var _ llm.Chatter = Responses{}

// item is one entry of the input. The fields that an entry doesn't have are left
// out.
type item struct {
	Type      string `json:"type,omitempty"`
	Role      string `json:"role,omitempty"`
	Content   any    `json:"content,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Output    any    `json:"output,omitempty"`
}

type inputPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

func (r Responses) parts(text string, pictures [][]byte) []inputPart {
	detail := r.client.Endpoint().Profile.Detail
	parts := make([]inputPart, 0, len(pictures)+1)
	if text != "" {
		parts = append(parts, inputPart{Type: "input_text", Text: text})
	}
	for _, picture := range pictures {
		parts = append(parts, inputPart{
			Type: "input_image", Detail: detail,
			ImageURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(picture),
		})
	}
	return parts
}

// input turns the messages into the items of this API. An answer of the model
// goes back as the items it came in, which carry its sealed thoughts; without
// them it is written again from its words and calls.
func (r Responses) input(messages []llm.Message) []any {
	var out []any
	for i := range messages {
		m := &messages[i]
		switch m.Role {
		case llm.RoleTool:
			var output any = m.Text
			if len(m.Pictures) > 0 {
				output = r.parts(m.Text, m.Pictures)
			}
			out = append(out, item{Type: "function_call_output", CallID: m.CallID, Output: output})
		case llm.RoleAssistant:
			var came []json.RawMessage
			// This package wrote it; anything else is written again.
			if len(m.Extra) > 0 && json.Unmarshal(m.Extra, &came) == nil && len(came) > 0 {
				for _, raw := range came {
					out = append(out, raw)
				}
				continue
			}
			if m.Text != "" {
				out = append(out, item{Role: "assistant", Content: m.Text})
			}
			for _, call := range m.Calls {
				out = append(out, item{Type: "function_call", CallID: call.ID, Name: call.Name, Arguments: string(call.Arguments)})
			}
		default:
			out = append(out, item{Role: "user", Content: r.parts(m.Text, m.Pictures)})
		}
	}
	return out
}

func (r Responses) body(req llm.ChatRequest) ([]byte, error) {
	if err := req.Check(); err != nil {
		return nil, err
	}
	out := map[string]any{
		"model": req.Model, "input": r.input(req.Messages), "max_output_tokens": req.MaxOutput,
		// Not kept by OpenAI, so its thoughts have to come back sealed.
		"store": false, "include": []string{"reasoning.encrypted_content"},
	}
	if req.System != "" {
		out["instructions"] = req.System
	}
	if req.Dialect.Effort != "" {
		out["reasoning"] = map[string]any{"effort": req.Dialect.Effort}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.Schema,
				// Left out, OpenAI rewrites the schema so that every field is
				// required, which the tools don't mean.
				"strict": false,
			})
		}
		out["tools"] = tools
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, errors.New("openaicompat: the request can't be encoded")
	}
	return data, nil
}

type answered struct {
	Status     string          `json:"status"`
	Error      json.RawMessage `json:"error"`
	Incomplete *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Output []json.RawMessage `json:"output"`
	Usage  *struct {
		InputTokens  *int64 `json:"input_tokens"`
		OutputTokens *int64 `json:"output_tokens"`
	} `json:"usage"`
}

type outputItem struct {
	Type      string `json:"type"`
	Status    string `json:"status"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
}

func (a *answered) usage() llm.Usage {
	u := a.Usage
	if u == nil || u.InputTokens == nil || u.OutputTokens == nil || *u.InputTokens <= 0 || *u.OutputTokens < 0 {
		return llm.Usage{}
	}
	return llm.Usage{Input: *u.InputTokens, Output: *u.OutputTokens, Known: true}
}

// Chat sends the conversation once.
func (r Responses) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	body, err := r.body(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	reply, err := r.do(ctx, llm.Call{
		Method: http.MethodPost, Path: "/responses", Body: body,
		Limit: llm.MaxAnswerBytes, Model: req.Model,
	})
	if err != nil {
		return llm.ChatResponse{}, err
	}

	var a answered
	if json.Unmarshal(reply.Body, &a) != nil {
		return llm.ChatResponse{}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
	}
	out := llm.ChatResponse{Usage: a.usage()}
	bad := func(raw []byte) (llm.ChatResponse, error) {
		var e llm.ProviderError
		if present(raw) {
			e = errorObject(raw)
		}
		return llm.ChatResponse{Usage: out.Usage}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, e)
	}
	if present(a.Error) {
		return bad(a.Error)
	}
	if a.Status != "completed" && a.Status != "incomplete" {
		return bad(nil)
	}

	var texts []string
	var found []llm.ToolCall
	refused := false
	for _, raw := range a.Output {
		var o outputItem
		if json.Unmarshal(raw, &o) != nil {
			return bad(nil)
		}
		switch o.Type {
		case "message":
			for _, c := range o.Content {
				switch c.Type {
				case "output_text":
					texts = append(texts, c.Text)
				case "refusal":
					refused = true
					texts = append(texts, c.Refusal)
				}
			}
		case "function_call":
			call := llm.ToolCall{Name: reply.Scrub(o.Name), Arguments: json.RawMessage(strings.TrimSpace(o.Arguments))}
			if reply.UsableID(o.CallID) {
				call.ID = o.CallID
			}
			if reply.HoldsKey(call.Arguments) {
				call.Refused, call.Arguments = "The arguments can't be used.", json.RawMessage("{}")
			}
			found = append(found, call)
		}
	}
	out.Text = reply.Scrub(strings.Join(texts, ""))

	reason, replaced := "", false
	if a.Incomplete != nil {
		reason = a.Incomplete.Reason
	}
	switch {
	case refused || reason == "content_filter":
		out.Finish = llm.FinishRefused
	// A call of an answer that is not complete must not run.
	case a.Status == "incomplete":
		out.Finish = llm.FinishLength
	case len(found) > 0:
		out.Finish = llm.FinishTools
		given := make([]string, len(found))
		for i := range found {
			given[i] = found[i].ID
		}
		if out.Calls, err = llm.CheckCalls(found, req.Tools, len(req.Messages)); err != nil {
			return bad(nil)
		}
		for i := range out.Calls {
			replaced = replaced || out.Calls[i].ID != given[i]
		}
	default:
		out.Finish = llm.FinishDone
	}
	// What came names the calls by the ids it came with. With one replaced, the
	// answer is written again from its words and calls.
	if !replaced && (out.Finish == llm.FinishTools || out.Finish == llm.FinishDone) {
		data, err := json.Marshal(a.Output)
		switch {
		case err == nil && len(data) <= llm.MaxExtra && !reply.HoldsKey(data):
			out.Extra = data
		// Calls can't be continued without it; a finished answer is still worth
		// having.
		case out.Finish == llm.FinishTools:
			return bad(nil)
		}
	}
	reply.Done(out.Usage)
	return out, nil
}
