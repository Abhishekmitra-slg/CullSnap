package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Chatter holds a conversation with tools. Like Provider it never retries and
// never spends: callers do both, so that one place decides about money.
type Chatter interface {
	// Chat sends the conversation once. Its errors are those of Complete.
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// Role is who a message of a conversation is from.
type Role string

// The roles of a message.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool" // the result of one call
)

// Message is one entry of a conversation.
type Message struct {
	Role     Role
	Text     string
	Pictures [][]byte   // JPEG; of a user or of a tool's result
	Calls    []ToolCall // of the assistant
	CallID   string     // of a tool's result
	// Extra is what the provider wants back unchanged with an answer of the
	// assistant's, such as its sealed thoughts. Only the adapter reads it.
	Extra json.RawMessage
}

// ToolSpec is a tool that the model is offered.
type ToolSpec struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON Schema of the arguments, an object
}

// ToolCall is the model asking for a tool.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage // always a JSON object
	// Refused says why the call must not run. It still has to be answered, with
	// these words, because the conversation is not complete without a result.
	Refused string
	// Extra is what the provider wants back unchanged with the call.
	Extra json.RawMessage
}

// ChatRequest is a conversation to continue.
type ChatRequest struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxOutput int // tokens, thinking included
	Dialect   Dialect
}

// FinishTools ends an answer that asks for tools.
const FinishTools Finish = "tools"

// ChatResponse is the model's next turn.
type ChatResponse struct {
	Text   string
	Calls  []ToolCall // empty unless Finish is FinishTools
	Finish Finish
	Usage  Usage
	Extra  json.RawMessage // goes into the assistant's Message
}

// The bounds of what a model's answer may ask for.
const (
	maxCalls     = 32
	maxArguments = 64 << 10
)

// toolName is what every provider accepts as the name of a tool.
var toolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// unknownTool stands for a name that no provider would take back.
const unknownTool = "unknown_tool"

// Check says whether the request can be sent: the tools have usable names, and
// every call of the assistant is followed by its result, which providers insist
// on and a shortened conversation could lose.
func (r ChatRequest) Check() error {
	if r.Model == "" || r.MaxOutput <= 0 || len(r.Messages) == 0 {
		return errors.New("llm: a conversation needs a model, an output limit and a message")
	}
	names := map[string]bool{}
	for _, tool := range r.Tools {
		if !toolName.MatchString(tool.Name) || names[tool.Name] || !isObject(tool.Schema) {
			return fmt.Errorf("llm: the tool %q has a bad or repeated name or no schema", tool.Name)
		}
		names[tool.Name] = true
	}
	var open []string // the calls that still wait for a result, in order
	for i := range r.Messages {
		m := &r.Messages[i]
		switch {
		case m.Role == RoleTool:
			if len(open) == 0 || m.CallID != open[0] {
				return fmt.Errorf("llm: message %d is a result that no call waits for", i)
			}
			open = open[1:]
		case len(open) > 0:
			return fmt.Errorf("llm: message %d comes before the result of a call", i)
		case m.Role == RoleAssistant:
			for _, call := range m.Calls {
				open = append(open, call.ID)
			}
		case m.Role != RoleUser:
			return fmt.Errorf("llm: message %d has no known role", i)
		}
	}
	if len(open) > 0 {
		return errors.New("llm: the last calls have no results")
	}
	return nil
}

// CheckCalls judges the calls of an answer, for the adapters. A call of a tool
// that was not offered, or with arguments that are no object, is marked as
// refused and made safe to send back. It fails if the answer can't be continued
// at all: too many calls, or two with one id. A call without an id gets one
// from turn, which has to differ from answer to answer of a conversation.
func CheckCalls(calls []ToolCall, offered []ToolSpec, turn int) ([]ToolCall, error) {
	if len(calls) > maxCalls {
		return nil, fmt.Errorf("llm: %d calls in one answer", len(calls))
	}
	names := map[string]bool{}
	for _, tool := range offered {
		names[tool.Name] = true
	}
	ids := map[string]bool{}
	out := make([]ToolCall, 0, len(calls))
	for i, call := range calls {
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d_%d", turn, i)
		}
		if ids[call.ID] {
			return nil, errors.New("llm: two calls with one id")
		}
		ids[call.ID] = true
		switch {
		case !names[call.Name]:
			call.Refused = "There is no such tool."
			if !toolName.MatchString(call.Name) {
				call.Name = unknownTool
			}
		case len(call.Arguments) > maxArguments:
			call.Refused = "The arguments are too long."
		case len(call.Arguments) == 0:
			call.Arguments = json.RawMessage("{}")
		case !isObject(call.Arguments):
			call.Refused = "The arguments are not a JSON object."
		}
		if call.Refused != "" {
			call.Arguments = json.RawMessage("{}")
		}
		out = append(out, call)
	}
	return out, nil
}

// isObject reports whether data is one JSON object.
func isObject(data json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(data, &object) == nil && object != nil
}
