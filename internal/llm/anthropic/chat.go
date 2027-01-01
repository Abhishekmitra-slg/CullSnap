package anthropic

import (
	"bytes"
	"context"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

var _ llm.Chatter = (*Provider)(nil)

// chatBlock is a block of a message of a conversation.
type chatBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Source    *source         `json:"source,omitempty"`
	ID        string          `json:"id,omitempty"`          // of tool_use
	Name      string          `json:"name,omitempty"`        // of tool_use
	Input     json.RawMessage `json:"input,omitempty"`       // of tool_use
	ToolUseID string          `json:"tool_use_id,omitempty"` // of tool_result
	Content   []block         `json:"content,omitempty"`     // of tool_result
}

// chatMessage holds its blocks encoded, so that those of the model can go back
// as they came.
type chatMessage struct {
	Role    string            `json:"role"`
	Content []json.RawMessage `json:"content"`
}

// picturesAndText returns the blocks of a message's pictures and words. The API
// refuses an empty block of text.
func picturesAndText(pictures [][]byte, text string) []block {
	var out []block
	for _, picture := range pictures {
		out = append(out, block{Type: "image", Source: &source{
			Type: "base64", MediaType: "image/jpeg", Data: base64.StdEncoding.EncodeToString(picture),
		}})
	}
	if text != "" {
		out = append(out, block{Type: "text", Text: text})
	}
	return out
}

// asItCame returns the blocks that the model answered with, if the message still
// has the same calls. The API refuses a conversation whose sealed thoughts, or
// the blocks around them, were changed.
func asItCame(m *llm.Message) ([]json.RawMessage, bool) {
	var blocks []json.RawMessage
	if len(m.Extra) == 0 || json.Unmarshal(m.Extra, &blocks) != nil || len(blocks) == 0 {
		return nil, false
	}
	var ids []string
	for _, raw := range blocks {
		var b chatBlock
		if json.Unmarshal(raw, &struct {
			Type *string `json:"type"`
			ID   *string `json:"id"`
		}{&b.Type, &b.ID}) != nil || b.Type == "" {
			return nil, false
		}
		if b.Type == "tool_use" {
			ids = append(ids, b.ID)
		}
	}
	same := slices.EqualFunc(ids, m.Calls, func(id string, call llm.ToolCall) bool { return id == call.ID })
	return blocks, same
}

// conversation turns the messages into those of this API. Results and what the
// person says after them share one message, the results first.
func conversation(messages []llm.Message) ([]chatMessage, error) {
	var out []chatMessage
	var failed error
	add := func(role string, blocks ...json.RawMessage) {
		if len(blocks) == 0 {
			return
		}
		if last := len(out) - 1; last >= 0 && out[last].Role == role {
			out[last].Content = append(out[last].Content, blocks...)
			return
		}
		out = append(out, chatMessage{Role: role, Content: blocks})
	}
	encode := func(b any) json.RawMessage {
		data, err := json.Marshal(b)
		if err != nil {
			failed = err
		}
		return data
	}
	for i := range messages {
		m := &messages[i]
		switch m.Role {
		case llm.RoleTool:
			add("user", encode(chatBlock{Type: "tool_result", ToolUseID: m.CallID, Content: picturesAndText(m.Pictures, m.Text)}))
		case llm.RoleAssistant:
			if blocks, ok := asItCame(m); ok {
				add("assistant", blocks...)
				continue
			}
			var blocks []json.RawMessage
			if m.Text != "" {
				blocks = append(blocks, encode(block{Type: "text", Text: m.Text}))
			}
			for _, call := range m.Calls {
				blocks = append(blocks, encode(chatBlock{Type: "tool_use", ID: call.ID, Name: call.Name, Input: call.Arguments}))
			}
			add("assistant", blocks...)
		default:
			for _, b := range picturesAndText(m.Pictures, m.Text) {
				add("user", encode(b))
			}
		}
	}
	return out, failed
}

// chatBody builds the JSON of a request of a conversation, with the fields that
// body also sends or leaves out.
func (p *Provider) chatBody(req llm.ChatRequest) ([]byte, error) {
	if err := req.Check(); err != nil {
		return nil, err
	}
	profile := p.client.Endpoint().Profile
	out := map[string]any{}
	for name, value := range profile.Body {
		if !slices.Contains(reserved, name) {
			out[name] = value
		}
	}
	messages, err := conversation(req.Messages)
	if err != nil {
		// Not wrapped: it can quote the request.
		return nil, errors.New("anthropic: the request can't be encoded")
	}
	out["model"] = req.Model
	out["max_tokens"] = req.MaxOutput
	out["messages"] = messages
	if req.System != "" {
		out["system"] = req.System
	}
	if req.Dialect.Effort != "" {
		out["output_config"] = map[string]any{"effort": req.Dialect.Effort}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			tools = append(tools, map[string]any{
				"name": tool.Name, "description": tool.Description, "input_schema": tool.Schema,
			})
		}
		out["tools"] = tools
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, errors.New("anthropic: the request can't be encoded")
	}
	return data, nil
}

// Chat sends the conversation once.
func (p *Provider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	body, err := p.chatBody(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	reply, err := p.do(ctx, llm.Call{
		Method: http.MethodPost, Path: "/messages", Body: body,
		Limit: llm.MaxAnswerBytes, Model: req.Model,
	})
	if err != nil {
		return llm.ChatResponse{}, err
	}

	var a answer
	var content struct {
		Content json.RawMessage `json:"content"`
	}
	var blocks []chatBlock
	if json.Unmarshal(reply.Body, &a) != nil || json.Unmarshal(reply.Body, &content) != nil {
		return llm.ChatResponse{}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, llm.ProviderError{})
	}
	out := llm.ChatResponse{Usage: a.usage()}
	bad := func(e llm.ProviderError) (llm.ChatResponse, error) {
		return llm.ChatResponse{Usage: out.Usage}, reply.Fail(llm.BadAnswer, llm.BilledMaybe, e)
	}
	if a.Type == "error" || a.StopReason == "" {
		return bad(readError(reply.Body))
	}
	if json.Unmarshal(content.Content, &blocks) != nil {
		return bad(llm.ProviderError{})
	}

	var texts []string
	var calls []llm.ToolCall
	for i := range blocks {
		b := &blocks[i]
		switch b.Type {
		case "text":
			texts = append(texts, b.Text)
		case "tool_use":
			// The call goes back as it came with every later request, so one
			// that the API would not take back would stop the conversation.
			var input map[string]json.RawMessage
			if !reply.UsableID(b.ID) || json.Unmarshal(b.Input, &input) != nil || input == nil {
				return bad(llm.ProviderError{})
			}
			calls = append(calls, llm.ToolCall{ID: b.ID, Name: reply.Scrub(b.Name), Arguments: b.Input})
		}
	}
	out.Text = reply.Scrub(strings.Join(texts, "\n\n"))

	// Only an answer that stopped for its calls has them complete.
	switch {
	case a.StopReason == "tool_use":
		if len(calls) == 0 {
			return bad(llm.ProviderError{})
		}
		out.Finish = llm.FinishTools
		out.Calls, err = llm.CheckCalls(calls, req.Tools, len(req.Messages))
		// A changed name is one that no provider takes back.
		if err != nil || !slices.EqualFunc(calls, out.Calls, func(a, b llm.ToolCall) bool { return a.Name == b.Name }) {
			out.Calls = nil
			return bad(llm.ProviderError{})
		}
	case len(calls) > 0 && finish(a.StopReason) == llm.FinishDone:
		return bad(llm.ProviderError{})
	default:
		out.Finish = finish(a.StopReason)
	}
	if out.Finish == llm.FinishTools || out.Finish == llm.FinishDone {
		var ok bool
		// Calls can't be continued without it; a finished answer is still worth
		// having.
		if out.Extra, ok = keep(reply, content.Content); !ok && out.Finish == llm.FinishTools {
			return bad(llm.ProviderError{})
		}
	}
	reply.Done(out.Usage)
	return out, nil
}

// keep packs the blocks that go back with the assistant's message. It fails if
// they are too large or hold the key: they can't be changed, only sent back as
// they are or not at all.
func keep(reply *llm.Reply, content json.RawMessage) (json.RawMessage, bool) {
	var small bytes.Buffer
	if json.Compact(&small, content) != nil || small.Len() > llm.MaxExtra || reply.HoldsKey(small.Bytes()) {
		return nil, false
	}
	return small.Bytes(), true
}
