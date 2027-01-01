package openaicompat

import (
	"bytes"
	"context"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

var _ llm.Chatter = (*Provider)(nil)

const (
	// maxExtra bounds what is kept of a provider's own fields to send back.
	maxExtra = 256 << 10
	// maxID bounds the id of a call, which is sent back and paid for with every
	// later request.
	maxID = 128
)

// extra is what a message of the assistant gets back with it.
type extra struct {
	// ReasoningDetails are OpenRouter's sealed thoughts.
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
	// ReasoningContent is DeepSeek's thinking, which it refuses to go on without.
	// It is readable: never shown, stored or logged.
	ReasoningContent json.RawMessage `json:"reasoning_content,omitempty"`
}

// pictureFollows is the result of a tool that returns pictures. A result can
// only hold text in this API, so the pictures come in the next message.
const pictureFollows = "(The picture follows.)"

type chatCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	// Gemini's sealed thoughts, which it refuses to go on without.
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCalls  []chatCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	extra
}

// pictures returns the parts for JPEG pictures.
func (p *Provider) pictures(pictures [][]byte) []part {
	profile := p.client.Endpoint().Profile
	content := make([]part, 0, len(pictures)+1)
	for _, picture := range pictures {
		url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(picture)
		var image any = imageURL{URL: url, Detail: profile.Detail}
		if profile.PictureForm == llm.PictureString {
			image = url
		}
		content = append(content, part{Type: "image_url", ImageURL: image})
	}
	return content
}

// conversation turns the messages into those of this API. The pictures of
// results go into one message after the last result, so that the results stay
// together.
func (p *Provider) conversation(req llm.ChatRequest) []chatMessage {
	var out []chatMessage
	if req.System != "" {
		out = append(out, chatMessage{Role: "system", Content: req.System})
	}
	var waiting []part
	flush := func() {
		if len(waiting) > 0 {
			out = append(out, chatMessage{Role: "user", Content: waiting})
			waiting = nil
		}
	}
	for i := range req.Messages {
		m := &req.Messages[i]
		switch m.Role {
		case llm.RoleTool:
			text := m.Text
			if len(m.Pictures) > 0 {
				text = strings.TrimSpace(text + "\n" + pictureFollows)
				waiting = append(waiting, part{Type: "text", Text: "Pictures of the result of " + m.CallID + ":"})
				waiting = append(waiting, p.pictures(m.Pictures)...)
			}
			out = append(out, chatMessage{Role: "tool", ToolCallID: m.CallID, Content: text})
		case llm.RoleAssistant:
			flush()
			message := chatMessage{Role: "assistant", Content: m.Text}
			// This package wrote it; anything else is left out.
			if len(m.Extra) > 0 && json.Unmarshal(m.Extra, &message.extra) != nil {
				message.extra = extra{}
			}
			for _, call := range m.Calls {
				c := chatCall{ID: call.ID, Type: "function", ExtraContent: call.Extra}
				c.Function.Name, c.Function.Arguments = call.Name, string(call.Arguments)
				message.ToolCalls = append(message.ToolCalls, c)
			}
			if m.Text == "" && len(m.Calls) > 0 {
				message.Content = nil
			}
			out = append(out, message)
		default:
			flush()
			if len(m.Pictures) == 0 {
				out = append(out, chatMessage{Role: "user", Content: m.Text})
				continue
			}
			content := append(p.pictures(m.Pictures), part{Type: "text", Text: m.Text})
			out = append(out, chatMessage{Role: "user", Content: content})
		}
	}
	flush()
	return out
}

func (p *Provider) chatBody(req llm.ChatRequest) ([]byte, error) {
	if err := req.Check(); err != nil {
		return nil, err
	}
	profile := p.client.Endpoint().Profile
	field := req.Dialect.MaxTokens
	if field == "" {
		field = profile.Dialect.MaxTokens
	}
	if field != llm.MaxTokens && field != llm.MaxCompletionTokens {
		return nil, fmt.Errorf("openaicompat: unknown output limit field %q", field)
	}
	out := map[string]any{}
	for name, value := range profile.Body {
		if !slices.Contains(reserved, name) {
			out[name] = value
		}
	}
	out["model"] = req.Model
	out["messages"] = p.conversation(req)
	out[field] = req.MaxOutput
	if req.Dialect.Effort != "" {
		out["reasoning_effort"] = req.Dialect.Effort
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": tool.Name, "description": tool.Description, "parameters": tool.Schema,
			}})
		}
		out["tools"] = tools
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, errors.New("openaicompat: the request can't be encoded")
	}
	return data, nil
}

// answeredCall is a call as servers send it: most write the arguments as a
// string, some as the object itself.
type answeredCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
	ExtraContent json.RawMessage `json:"extra_content"`
}

// finished are the reasons with which an answer that holds calls is complete.
// Any other is taken as cut off: a call that is not complete must not run.
var finished = []string{"tool_calls", "stop", "function_call", "tool_use", "end_turn"}

// asking are the reasons that announce calls.
var asking = []string{"tool_calls", "function_call", "tool_use"}

// holdsKey reports whether the key is in JSON, as written or as it is read: a
// server can write it with escapes, in a value or in a name.
func holdsKey(reply *llm.Reply, raw []byte) bool {
	if reply.Scrub(string(raw)) != string(raw) {
		return true
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err != nil {
			return false // the end, or no JSON: then the text above is all there is
		}
		if s, ok := token.(string); ok && reply.Scrub(s) != s {
			return true
		}
	}
}

// usableID reports whether an id can be sent back as it is.
func usableID(reply *llm.Reply, id string) bool {
	return len(id) <= maxID && reply.Scrub(id) == id &&
		strings.IndexFunc(id, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

// toolCall reads one call. What can't be used as the model wrote it is refused
// or replaced, never changed and run.
func toolCall(reply *llm.Reply, a answeredCall) (llm.ToolCall, bool) {
	call := llm.ToolCall{Name: reply.Scrub(a.Function.Name)}
	if usableID(reply, a.ID) {
		call.ID = a.ID
	}
	if present(a.ExtraContent) {
		if len(a.ExtraContent) > maxExtra || holdsKey(reply, a.ExtraContent) {
			return llm.ToolCall{}, false
		}
		call.Extra = a.ExtraContent
	}
	arguments := string(a.Function.Arguments)
	var text string
	if json.Unmarshal(a.Function.Arguments, &text) == nil {
		arguments = strings.TrimSpace(text)
	}
	if holdsKey(reply, []byte(arguments)) {
		call.Refused = "The arguments can't be used."
		arguments = "{}"
	}
	call.Arguments = json.RawMessage(arguments)
	return call, true
}

// Chat sends the conversation once.
func (p *Provider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	body, err := p.chatBody(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	reply, err := p.do(ctx, llm.Call{
		Method: http.MethodPost, Path: "/chat/completions", Body: body,
		Limit: llm.MaxAnswerBytes, Model: req.Model,
	})
	if err != nil {
		return llm.ChatResponse{}, err
	}

	var c completion
	var calls struct {
		Choices []struct {
			Message struct {
				ToolCalls []answeredCall `json:"tool_calls"`
				extra
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(reply.Body, &c) != nil {
		return llm.ChatResponse{}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
	}
	out := llm.ChatResponse{Usage: c.usage(p.client.Endpoint().Profile.CostInUsage)}
	bad := func(raw []byte) (llm.ChatResponse, error) {
		var e llm.ProviderError
		if present(raw) {
			e = errorObject(raw)
		}
		return llm.ChatResponse{Usage: out.Usage}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, e)
	}
	if present(c.Error) {
		return bad(c.Error)
	}
	if len(c.Choices) == 0 || json.Unmarshal(reply.Body, &calls) != nil {
		return bad(nil)
	}
	choice := c.Choices[0]
	if present(choice.Error) || choice.FinishReason == "error" {
		return bad(choice.Error)
	}
	if choice.Message.Content != nil {
		out.Text = reply.Scrub(*choice.Message.Content)
	}
	answer := calls.Choices[0].Message
	reason := choice.FinishReason
	// With no reason at all, only the billed output tells that nothing is missing.
	complete := slices.Contains(finished, reason) || reason == "" && out.Usage.Known
	cut := len(answer.ToolCalls) > 0 &&
		(!complete || out.Usage.Known && out.Usage.Output >= int64(req.MaxOutput))
	switch {
	case choice.Message.Refusal != nil && *choice.Message.Refusal != "", reason == "content_filter":
		out.Finish = llm.FinishRefused
	case reason == "length" || cut:
		out.Finish = llm.FinishLength
	case len(answer.ToolCalls) > 0:
		out.Finish = llm.FinishTools
		found := make([]llm.ToolCall, 0, len(answer.ToolCalls))
		for _, a := range answer.ToolCalls {
			call, ok := toolCall(reply, a)
			if !ok {
				return bad(nil)
			}
			found = append(found, call)
		}
		if out.Calls, err = llm.CheckCalls(found, req.Tools, len(req.Messages)); err != nil {
			return bad(nil)
		}
	case slices.Contains(asking, reason):
		return bad(nil)
	default:
		out.Finish = llm.FinishDone
	}
	if out.Finish == llm.FinishTools || out.Finish == llm.FinishDone {
		var ok bool
		// Calls can't be continued without it; a finished answer is still worth
		// having.
		if out.Extra, ok = keep(reply, answer.extra); !ok && out.Finish == llm.FinishTools {
			return llm.ChatResponse{Usage: out.Usage}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
		}
	}
	reply.Done(out.Usage)
	return out, nil
}

// keep packs what goes back with the assistant's message. It fails if that is
// too large or holds the key.
func keep(reply *llm.Reply, e extra) (json.RawMessage, bool) {
	if !present(e.ReasoningDetails) {
		e.ReasoningDetails = nil
	}
	if !present(e.ReasoningContent) {
		e.ReasoningContent = nil
	}
	if e.ReasoningDetails == nil && e.ReasoningContent == nil {
		return nil, true
	}
	data, err := json.Marshal(e)
	if err != nil || len(data) > maxExtra || holdsKey(reply, data) {
		return nil, false
	}
	return data, true
}
