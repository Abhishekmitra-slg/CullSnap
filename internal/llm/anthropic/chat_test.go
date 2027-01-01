package anthropic_test

import (
	"context"
	"cullsnap/internal/llm"
	"encoding/base64"
	"encoding/json"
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

func chatter(t *testing.T, f *fake) llm.Chatter {
	t.Helper()
	c, ok := provider(t, f, testKey).(llm.Chatter)
	require.True(t, ok)
	return c
}

func conversation(more ...llm.Message) llm.ChatRequest {
	return llm.ChatRequest{
		Model: "claude-haiku-5-5", System: "system text", Tools: tools, MaxOutput: 4096,
		Messages: append([]llm.Message{{Role: llm.RoleUser, Text: "user text"}}, more...),
	}
}

func answered(stop, content string) string {
	return fmt.Sprintf(`{"type":"message","content":%s,"stop_reason":%q,"usage":{"input_tokens":100,"output_tokens":20}}`,
		content, stop)
}

// sent returns the messages of the last request.
func sent(t *testing.T, f *fake) string {
	t.Helper()
	var body struct {
		Messages json.RawMessage `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(f.requests[len(f.requests)-1].body, &body))
	return string(body.Messages)
}

const (
	thought = `{"type":"thinking","thinking":"","signature":"sealed"}`
	said    = `{"type":"text","text":"Let me look."}`
	showA   = `{"type":"tool_use","id":"a","name":"show_picture","input":{"n":1}}`
	markB   = `{"type":"tool_use","id":"b","name":"mark","input":{"stars":3}}`
)

func results() []llm.Message {
	return []llm.Message{
		{Role: llm.RoleTool, CallID: "a", Text: "the photo", Pictures: [][]byte{[]byte("jpeg")}},
		{Role: llm.RoleTool, CallID: "b"},
		{Role: llm.RoleUser, Text: "and then?"},
	}
}

var resultBlocks = `{"type":"tool_result","tool_use_id":"a","content":[{"type":"image","source":` +
	`{"type":"base64","media_type":"image/jpeg","data":"` + base64.StdEncoding.EncodeToString([]byte("jpeg")) + `"}},` +
	`{"type":"text","text":"the photo"}]},{"type":"tool_result","tool_use_id":"b"},{"type":"text","text":"and then?"}`

// A call, its result with a picture, and the model's blocks sent back as they came.
func TestChatRoundTrip(t *testing.T) {
	blocks := "[" + strings.Join([]string{thought, said, showA, markB}, ",") + "]"
	f := (&fake{}).add(http.StatusOK, answered("tool_use", blocks)).
		add(http.StatusOK, answered("end_turn", `[{"type":"text","text":"done"}]`))
	c := chatter(t, f)
	req := conversation()

	first, err := c.Chat(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, llm.FinishTools, first.Finish)
	assert.Equal(t, "Let me look.", first.Text)
	require.Len(t, first.Calls, 2)
	assert.JSONEq(t, `{"n":1}`, string(first.Calls[0].Arguments))
	assert.Empty(t, first.Calls[0].Refused+first.Calls[1].Refused)
	assert.Equal(t, int64(100), first.Usage.Input)

	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(f.requests[0].body, &body))
	assert.JSONEq(t, `[{"name":"show_picture","description":"Shows a photo.","input_schema":{"type":"object"}},`+
		`{"name":"mark","description":"Marks a photo.","input_schema":{"type":"object"}}]`, string(body["tools"]))
	for _, field := range []string{"output_config", "temperature", "thinking", "fallbacks", "tool_choice"} {
		assert.NotContains(t, body, field)
	}

	req.Messages = append(req.Messages, llm.Message{
		Role: llm.RoleAssistant, Text: first.Text, Calls: first.Calls, Extra: first.Extra,
	})
	req.Messages = append(req.Messages, results()...)
	second, err := c.Chat(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, llm.FinishDone, second.Finish)
	assert.Equal(t, "done", second.Text)
	assert.Empty(t, second.Calls)
	assert.JSONEq(t, `[{"role":"user","content":[{"type":"text","text":"user text"}]},`+
		`{"role":"assistant","content":`+blocks+`},`+
		`{"role":"user","content":[`+resultBlocks+`]}]`, sent(t, f))
}

// Without the model's blocks, or with blocks that no longer match the calls, the
// message is built from its words and calls.
func TestChatRebuilds(t *testing.T) {
	calls := []llm.ToolCall{
		{ID: "a", Name: "show_picture", Arguments: json.RawMessage(`{"n":1}`)},
		{ID: "b", Name: "mark", Arguments: json.RawMessage(`{"stars":3}`)},
	}
	for name, extra := range map[string]string{
		"none":                  "",
		"of another adapter":    `{"reasoning_details":[]}`,
		"other calls":           "[" + thought + "," + showA + "]",
		"blocks without a type": `[{"id":"a"}]`,
		"not blocks":            `["a"]`,
	} {
		t.Run(name, func(t *testing.T) {
			f := (&fake{}).add(http.StatusOK, answered("end_turn", `[]`))
			message := llm.Message{Role: llm.RoleAssistant, Text: "Let me look.", Calls: calls, Extra: json.RawMessage(extra)}
			_, err := chatter(t, f).Chat(context.Background(), conversation(append([]llm.Message{message}, results()...)...))
			require.NoError(t, err)
			assert.JSONEq(t, `[{"role":"user","content":[{"type":"text","text":"user text"}]},`+
				`{"role":"assistant","content":[`+said+`,`+showA+`,`+markB+`]},`+
				`{"role":"user","content":[`+resultBlocks+`]}]`, sent(t, f))
		})
	}
}

// Only an answer that stopped for its calls runs them.
func TestChatStops(t *testing.T) {
	call := "[" + showA + "]"
	for name, tc := range map[string]struct {
		stop, content string
		finish        llm.Finish
		bad           bool
	}{
		"cut off":                 {stop: "max_tokens", content: call, finish: llm.FinishLength},
		"too long a talk":         {stop: "model_context_window_exceeded", content: call, finish: llm.FinishLength},
		"refused":                 {stop: "refusal", content: call, finish: llm.FinishRefused},
		"unknown reason":          {stop: "pause_turn", content: call, finish: llm.FinishInvalid},
		"done with calls":         {stop: "end_turn", content: call, bad: true},
		"calls without any":       {stop: "tool_use", content: "[" + said + "]", bad: true},
		"no reason":               {stop: "", content: call, bad: true},
		"a block of wrong shape":  {stop: "tool_use", content: `[{"type":"tool_use","id":5}]`, bad: true},
		"two with one id":         {stop: "tool_use", content: "[" + showA + "," + showA + "]", bad: true},
		"an id that can't go on":  {stop: "tool_use", content: `[{"type":"tool_use","id":"a\n","name":"mark","input":{}}]`, bad: true},
		"input that is no object": {stop: "tool_use", content: `[{"type":"tool_use","id":"a","name":"mark","input":[1]}]`, bad: true},
		"a name no one takes back": {
			stop: "tool_use", content: `[{"type":"tool_use","id":"a","name":"../x y","input":{}}]`, bad: true,
		},
		"too much to keep": {
			stop: "tool_use", content: `[{"type":"thinking","signature":"` + strings.Repeat("s", llm.MaxExtra) + `"},` + showA + `]`, bad: true,
		},
		"the key in a thought": {
			stop: "tool_use", content: `[{"type":"thinking","thinking":"` + testKey + `"},` + showA + `]`, bad: true,
		},
		"the key written with escapes": {
			stop:    "tool_use",
			content: `[{"type":"tool_use","id":"a","name":"mark","input":{"k":"\u0073` + testKey[1:] + `"}}]`, bad: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := (&fake{}).add(http.StatusOK, answered(tc.stop, tc.content))
			got, err := chatter(t, f).Chat(context.Background(), conversation())
			assert.Empty(t, got.Calls)
			assert.Empty(t, got.Extra)
			assert.Equal(t, int64(100), got.Usage.Input, "what was used is counted either way")
			if tc.bad {
				var failed *llm.Error
				require.ErrorAs(t, err, &failed)
				assert.Equal(t, llm.BadAnswer, failed.Kind)
				assert.NotContains(t, err.Error(), testKey)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.finish, got.Finish)
		})
	}
}

// A finished answer whose blocks can't be kept is still worth having.
func TestChatDoneWithoutBlocks(t *testing.T) {
	f := (&fake{}).add(http.StatusOK, answered("end_turn", `[{"type":"text","text":"`+testKey+`"}]`))
	got, err := chatter(t, f).Chat(context.Background(), conversation())
	require.NoError(t, err)
	assert.Equal(t, llm.FinishDone, got.Finish)
	assert.NotContains(t, got.Text, testKey)
	assert.Empty(t, got.Extra)
}

func TestChatRefusesCalls(t *testing.T) {
	f := (&fake{}).add(http.StatusOK, answered("tool_use",
		`[{"type":"tool_use","id":"a","name":"delete_all","input":{"all":true}}]`))
	req := conversation()
	req.Dialect.Effort = "low"
	got, err := chatter(t, f).Chat(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, got.Calls, 1)
	assert.NotEmpty(t, got.Calls[0].Refused)
	assert.JSONEq(t, `{}`, string(got.Calls[0].Arguments))
	assert.Contains(t, string(f.requests[0].body), `"output_config":{"effort":"low"}`)

	// A conversation with a call that has no result is not sent.
	req.Messages = append(req.Messages, llm.Message{Role: llm.RoleAssistant, Calls: got.Calls})
	_, err = chatter(t, f).Chat(context.Background(), req)
	require.Error(t, err)
}
