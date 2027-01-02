package openaicompat_test

import (
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/openaicompat"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var tools = []llm.ToolSpec{
	{Name: "show_picture", Description: "Shows a photo.", Schema: json.RawMessage(`{"type":"object"}`)},
	{Name: "mark", Description: "Marks a photo.", Schema: json.RawMessage(`{"type":"object"}`)},
}

func chatter(t *testing.T, s *llmtest.Server, p llm.Profile) llm.Chatter {
	t.Helper()
	p.ChatAPI = "" // these are the tests of Chat Completions
	c, ok := provider(t, s, p).(llm.Chatter)
	require.True(t, ok)
	return c
}

func conversation(p llm.Profile, more ...llm.Message) llm.ChatRequest {
	return llm.ChatRequest{
		Model: "test-model", System: "system text", Tools: tools, MaxOutput: 4096, Dialect: p.Dialect,
		Messages: append([]llm.Message{{Role: llm.RoleUser, Text: "user text"}}, more...),
	}
}

// sent returns the messages of the last request.
func sent(t *testing.T, s *llmtest.Server) []map[string]json.RawMessage {
	t.Helper()
	requests := s.Requests()
	var body struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(requests[len(requests)-1].Body, &body))
	return body.Messages
}

// A call, its result with a picture, and what comes back with them.
func TestChatRoundTrip(t *testing.T) {
	for _, p := range llm.Profiles() {
		// Other adapters have their own round trip, in their own package.
		if p.Adapter != openaicompat.Adapter {
			continue
		}
		t.Run(p.ID, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(llmtest.Completion{
				Calls: []llmtest.ToolCall{
					{ID: "a", Name: "show_picture", Arguments: `{"n":1}`, Extra: `{"google":{"thought_signature":"sig-1"}}`},
					{ID: "b", Name: "mark", Arguments: `{"stars":3}`, Object: true},
				},
				Reasoning: `[{"type":"reasoning.encrypted","data":"sealed"}]`,
			}), llmtest.Answer("done"))
			c := chatter(t, s, p)
			req := conversation(p)

			first, err := c.Chat(context.Background(), req)
			require.NoError(t, err)
			assert.Equal(t, llm.FinishTools, first.Finish)
			require.Len(t, first.Calls, 2)
			assert.JSONEq(t, `{"n":1}`, string(first.Calls[0].Arguments))
			assert.JSONEq(t, `{"stars":3}`, string(first.Calls[1].Arguments))
			assert.Empty(t, first.Calls[0].Refused+first.Calls[1].Refused)
			assert.Equal(t, int64(100), first.Usage.Input)

			var body struct {
				Tools []struct {
					Type     string `json:"type"`
					Function struct {
						Name       string          `json:"name"`
						Parameters json.RawMessage `json:"parameters"`
					} `json:"function"`
				} `json:"tools"`
			}
			require.NoError(t, json.Unmarshal(s.Requests()[0].Body, &body))
			require.Len(t, body.Tools, 2)
			assert.Equal(t, "show_picture", body.Tools[0].Function.Name)

			req.Messages = append(req.Messages,
				llm.Message{Role: llm.RoleAssistant, Calls: first.Calls, Extra: first.Extra},
				llm.Message{Role: llm.RoleTool, CallID: "a", Text: "the photo", Pictures: [][]byte{[]byte("jpeg-1")}},
				llm.Message{Role: llm.RoleTool, CallID: "b", Text: "marked"},
			)
			second, err := c.Chat(context.Background(), req)
			require.NoError(t, err)
			assert.Equal(t, llm.FinishDone, second.Finish)
			assert.Equal(t, "done", second.Text)
			assert.Empty(t, second.Calls)

			messages := sent(t, s)
			var roles []string
			for _, m := range messages {
				roles = append(roles, strings.Trim(string(m["role"]), `"`))
			}
			// The picture comes after the last result: this API takes none in a result.
			assert.Equal(t, []string{"system", "user", "assistant", "tool", "tool", "user"}, roles)
			assert.JSONEq(t, `null`, string(messages[2]["content"]))
			assert.JSONEq(t, `[{"type":"reasoning.encrypted","data":"sealed"}]`, string(messages[2]["reasoning_details"]))
			assert.Contains(t, string(messages[2]["tool_calls"]), `"thought_signature":"sig-1"`)
			assert.Contains(t, string(messages[3]["content"]), "picture follows")
			assert.JSONEq(t, `"marked"`, string(messages[4]["content"]))
			assert.Contains(t, string(messages[5]["content"]), "result of a:")
			assert.Contains(t, string(messages[5]["content"]), "data:image/jpeg;base64,")
		})
	}
}

// A cut off answer runs no call, however complete one looks.
func TestChatCutOff(t *testing.T) {
	call := []llmtest.ToolCall{{ID: "a", Name: "mark", Arguments: `{"stars":5}`}}
	for name, answer := range map[string]llmtest.Completion{
		"said so":            {Calls: call, Finish: "length"},
		"another reason":     {Calls: call, Finish: "max_output_tokens"},
		"at the limit":       {Calls: call, PromptTokens: 100, CompletionTokens: 4096},
		"length, no call":    {Text: "half a sen", Finish: "length"},
		"refused with calls": {Calls: call, Finish: "content_filter"},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(answer))
			p := profile(t, "openai")
			got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			require.NoError(t, err)
			assert.Empty(t, got.Calls)
			assert.NotEqual(t, llm.FinishTools, got.Finish)
			assert.NotEqual(t, llm.FinishDone, got.Finish)
		})
	}
}

// Calls that must not run are marked, and can still be sent back with a result.
func TestChatHostileCalls(t *testing.T) {
	long := `{"x":"` + strings.Repeat("y", 70<<10) + `"}`
	for name, test := range map[string]struct {
		call     llmtest.ToolCall
		wantName string
		refused  bool
	}{
		"unknown tool":    {llmtest.ToolCall{ID: "a", Name: "delete_all", Arguments: `{}`}, "delete_all", true},
		"odd name":        {llmtest.ToolCall{ID: "a", Name: "../rm -rf\n", Arguments: `{}`}, "unknown_tool", true},
		"no name":         {llmtest.ToolCall{ID: "a", Arguments: `{}`}, "unknown_tool", true},
		"not JSON":        {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `{"stars":`}, "mark", true},
		"not an object":   {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `[1]`}, "mark", true},
		"null":            {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `null`}, "mark", true},
		"two objects":     {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `{}{}`}, "mark", true},
		"too long":        {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: long}, "mark", true},
		"empty arguments": {llmtest.ToolCall{ID: "a", Name: "mark", Arguments: ""}, "mark", false},
		"no id":           {llmtest.ToolCall{Name: "mark", Arguments: `{}`}, "mark", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{test.call}}))
			p := profile(t, "openai")
			c := chatter(t, s, p)
			req := conversation(p)
			got, err := c.Chat(context.Background(), req)
			require.NoError(t, err)
			require.Len(t, got.Calls, 1)
			assert.Equal(t, test.wantName, got.Calls[0].Name)
			assert.Equal(t, test.refused, got.Calls[0].Refused != "", got.Calls[0].Refused)
			assert.NotEmpty(t, got.Calls[0].ID)
			assert.JSONEq(t, `{}`, string(got.Calls[0].Arguments))

			req.Messages = append(req.Messages,
				llm.Message{Role: llm.RoleAssistant, Calls: got.Calls},
				llm.Message{Role: llm.RoleTool, CallID: got.Calls[0].ID, Text: "answered"})
			_, err = c.Chat(context.Background(), req)
			require.NoError(t, err)
		})
	}
}

// Answers that can't be continued are failures, and may have been billed.
func TestChatBadAnswers(t *testing.T) {
	many := make([]llmtest.ToolCall, 33)
	for i := range many {
		many[i] = llmtest.ToolCall{ID: fmt.Sprint(i), Name: "mark", Arguments: `{}`}
	}
	one := llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `{}`}
	for name, step := range map[string]llmtest.Step{
		"too many calls": llmtest.Complete(llmtest.Completion{Calls: many}),
		"one id twice":   llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{one, one}}),
		"calls, no call": llmtest.Complete(llmtest.Completion{Finish: "tool_calls"}),
		"old form":       llmtest.Complete(llmtest.Completion{Finish: "function_call"}),
		"announced":      llmtest.Complete(llmtest.Completion{Finish: "tool_use"}),
		"key in extra": llmtest.Complete(llmtest.Completion{
			Calls: []llmtest.ToolCall{one}, Reasoning: `["` + marker + `"]`,
		}),
		"huge extra": llmtest.Complete(llmtest.Completion{
			Calls: []llmtest.ToolCall{one}, Reasoning: `["` + strings.Repeat("r", 300<<10) + `"]`,
		}),
		"error inside": llmtest.ErrorInside(),
		"not JSON":     llmtest.InvalidJSON(),
		"no choices":   llmtest.Raw(http.StatusOK, "application/json", `{"choices":[]}`),
		"odd calls":    llmtest.Raw(http.StatusOK, "application/json", `{"choices":[{"message":{"tool_calls":"x"}}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(step)
			p := profile(t, "openai")
			got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			var failed *llm.Error
			require.True(t, errors.As(err, &failed), "%v", err)
			assert.Equal(t, llm.BadAnswer, failed.Kind)
			assert.Equal(t, llm.BilledMaybe, failed.Billed)
			assert.Empty(t, got.Calls)
			assert.NotContains(t, err.Error()+failed.Detail(), marker)
		})
	}
}

// A conversation that a provider would refuse is never sent.
func TestChatRequestChecked(t *testing.T) {
	p := profile(t, "openai")
	calls := []llm.ToolCall{{ID: "a", Name: "mark", Arguments: json.RawMessage(`{}`)}}
	asked := llm.Message{Role: llm.RoleAssistant, Calls: calls}
	result := llm.Message{Role: llm.RoleTool, CallID: "a", Text: "ok"}
	for name, change := range map[string]func(*llm.ChatRequest){
		"no model":      func(r *llm.ChatRequest) { r.Model = "" },
		"no limit":      func(r *llm.ChatRequest) { r.MaxOutput = 0 },
		"no messages":   func(r *llm.ChatRequest) { r.Messages = nil },
		"no result":     func(r *llm.ChatRequest) { r.Messages = append(r.Messages, asked) },
		"no call":       func(r *llm.ChatRequest) { r.Messages = append(r.Messages, result) },
		"user between":  func(r *llm.ChatRequest) { r.Messages = append(r.Messages, asked, r.Messages[0], result) },
		"unknown role":  func(r *llm.ChatRequest) { r.Messages = append(r.Messages, llm.Message{Role: "system"}) },
		"tool twice":    func(r *llm.ChatRequest) { r.Tools = []llm.ToolSpec{tools[0], tools[0]} },
		"tool no shape": func(r *llm.ChatRequest) { r.Tools = []llm.ToolSpec{{Name: "x"}} },
		"odd limit":     func(r *llm.ChatRequest) { r.Dialect.MaxTokens = "tools" },
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			req := conversation(p)
			change(&req)
			_, err := chatter(t, s, p).Chat(context.Background(), req)
			require.Error(t, err)
			assert.Zero(t, s.Count())
		})
	}
}

// A refused request keeps its meaning, and its error never shows the key.
func TestChatErrors(t *testing.T) {
	s := llmtest.New(t)
	s.Script(llmtest.Error(http.StatusUnauthorized, "invalid_api_key", ""))
	p := profile(t, "openai")
	_, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
	var failed *llm.Error
	require.True(t, errors.As(err, &failed))
	assert.Equal(t, llm.Auth, failed.Kind)
	assert.NotContains(t, err.Error()+failed.Detail(), marker)
	assert.Equal(t, 1, s.Count(), "Chat never retries")
}

// Only a profile's own fields reach the body; none replaces the conversation's.
func TestChatProfileBody(t *testing.T) {
	s := llmtest.New(t)
	p := profile(t, "openai")
	p.Body = map[string]any{"tools": "x", "tool_choice": "required", "stream": true, "store": false}
	req := conversation(p)
	req.Tools = nil
	_, err := chatter(t, s, p).Chat(context.Background(), req)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(s.Requests()[0].Body, &body))
	assert.NotContains(t, body, "tools")
	assert.NotContains(t, body, "tool_choice")
	assert.NotContains(t, body, "stream")
	assert.Equal(t, false, body["store"])
}

// escaped writes every character of s as a JSON escape.
func escaped(s string) string {
	var b strings.Builder
	for _, r := range s {
		fmt.Fprintf(&b, `\u%04x`, r)
	}
	return b.String()
}

// Arguments run as the model wrote them or not at all, also if the key is in
// them in a form that only reading the JSON shows.
func TestChatKeyInArguments(t *testing.T) {
	for name, arguments := range map[string]string{
		"a part":        `{"reason":"see ` + marker[:10] + ` ok"}`,
		"escaped value": `{"reason":"` + escaped(marker) + `"}`,
		"escaped name":  `{"` + escaped(marker) + `":1}`,
		"nested":        `{"a":[{"b":"` + escaped(marker) + `"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "a", Name: "mark", Arguments: arguments}}}))
			p := profile(t, "openai")
			got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			require.NoError(t, err)
			require.Len(t, got.Calls, 1)
			assert.NotEmpty(t, got.Calls[0].Refused)
			assert.JSONEq(t, `{}`, string(got.Calls[0].Arguments))
		})
	}
}

// What goes back to the provider never holds the key, however it is written.
func TestChatKeyInExtra(t *testing.T) {
	call := llmtest.ToolCall{ID: "a", Name: "mark", Arguments: `{}`}
	withExtra := call
	withExtra.Extra = `{"x":"` + escaped(marker) + `"}`
	for name, answer := range map[string]llmtest.Completion{
		"of a call":     {Calls: []llmtest.ToolCall{withExtra}},
		"of the answer": {Calls: []llmtest.ToolCall{call}, Reasoning: `[{"` + escaped(marker) + `":1}]`},
		"thinking":      {Calls: []llmtest.ToolCall{call}, Thinking: "the key is " + marker},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(answer))
			p := profile(t, "openai")
			_, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			var failed *llm.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, llm.BadAnswer, failed.Kind)
		})
	}
	// An answer without calls is still worth having; what can't go back is dropped.
	s := llmtest.New(t)
	s.Script(llmtest.Complete(llmtest.Completion{Text: "done", Thinking: marker}))
	p := profile(t, "openai")
	got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
	require.NoError(t, err)
	assert.Equal(t, "done", got.Text)
	assert.Empty(t, got.Extra)
}

// DeepSeek wants its thinking back, also of answers without a call.
func TestChatThinking(t *testing.T) {
	s := llmtest.New(t)
	s.Script(llmtest.Complete(llmtest.Completion{Text: "one", Thinking: "I think"}), llmtest.Answer("two"))
	p := profile(t, "custom")
	c := chatter(t, s, p)
	req := conversation(p)
	first, err := c.Chat(context.Background(), req)
	require.NoError(t, err)
	req.Messages = append(req.Messages,
		llm.Message{Role: llm.RoleAssistant, Text: first.Text, Extra: first.Extra},
		llm.Message{Role: llm.RoleUser, Text: "go on"})
	_, err = c.Chat(context.Background(), req)
	require.NoError(t, err)
	assert.JSONEq(t, `"I think"`, string(sent(t, s)[2]["reasoning_content"]))
}

// Without a finish reason, only the billed output says that nothing is missing.
func TestChatNoFinishReason(t *testing.T) {
	call := []llmtest.ToolCall{{ID: "a", Name: "mark", Arguments: `{}`}}
	for name, test := range map[string]struct {
		noUsage bool
		want    llm.Finish
	}{
		"with usage": {false, llm.FinishTools},
		"without":    {true, llm.FinishLength},
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(llmtest.Completion{Calls: call, NoFinish: true, NoUsage: test.noUsage}))
			p := profile(t, "openai")
			got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			require.NoError(t, err)
			assert.Equal(t, test.want, got.Finish)
			assert.Equal(t, test.want == llm.FinishTools, len(got.Calls) == 1)
		})
	}
}

// An id is sent back and paid for with every request, so an odd one is replaced.
func TestChatOddIDs(t *testing.T) {
	for name, id := range map[string]string{
		"long": strings.Repeat("i", 129), "not ASCII": "é", "control": "a\nb", "the key": marker,
	} {
		t.Run(name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: id, Name: "mark", Arguments: `{}`}}}))
			p := profile(t, "openai")
			got, err := chatter(t, s, p).Chat(context.Background(), conversation(p))
			require.NoError(t, err)
			require.Len(t, got.Calls, 1)
			assert.Equal(t, "call_1_0", got.Calls[0].ID)
		})
	}
}
