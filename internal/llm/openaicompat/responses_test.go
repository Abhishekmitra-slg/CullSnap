package openaicompat_test

import (
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/openaicompat"
	"cullsnap/internal/secrets"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func responsesFor(t *testing.T, server *llmtest.Server) openaicompat.Responses {
	t.Helper()
	profile, ok := llm.ProfileByID("openai")
	require.True(t, ok)
	require.Equal(t, openaicompat.ChatResponses, profile.ChatAPI)
	key, err := secrets.NewKey(marker)
	require.NoError(t, err)
	p, err := openaicompat.New(server.Endpoint(profile, key))
	require.NoError(t, err)
	return openaicompat.Responses{Provider: p}
}

func answerWith(body string) llmtest.Step {
	return llmtest.Raw(http.StatusOK, "application/json", body)
}

const usage = `"usage":{"input_tokens":120,"output_tokens":30,"total_tokens":150}`

var tool = llm.ToolSpec{Name: "photo_view", Description: "Looks.", Schema: json.RawMessage(`{"type":"object"}`)}

func TestResponsesHoldAConversation(t *testing.T) {
	server := llmtest.New(t)
	chatter := responsesFor(t, server)
	server.Script(
		answerWith(`{"status":"completed",`+usage+`,"output":[
			{"type":"reasoning","id":"rs_1","encrypted_content":"sealed"},
			{"type":"function_call","id":"fc_1","call_id":"call_1","name":"photo_view","arguments":"{}"}]}`),
		answerWith(`{"status":"completed",`+usage+`,"output":[
			{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Sharp."}]}]}`))
	req := llm.ChatRequest{
		Model: "gpt-6.1-sol", System: "You are here.", Tools: []llm.ToolSpec{tool}, MaxOutput: 100,
		Messages: []llm.Message{{Role: llm.RoleUser, Text: "Look"}},
	}

	first, err := chatter.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, llm.FinishTools, first.Finish)
	require.Len(t, first.Calls, 1)
	assert.Equal(t, int64(120), first.Usage.Input)

	req.Messages = append(req.Messages,
		llm.Message{Role: llm.RoleAssistant, Calls: first.Calls, Extra: first.Extra},
		llm.Message{Role: llm.RoleTool, CallID: first.Calls[0].ID, Text: "Here.", Pictures: [][]byte{[]byte("jpeg")}})
	second, err := chatter.Chat(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, llm.FinishDone, second.Finish)
	assert.Equal(t, "Sharp.", second.Text)

	sent := server.Requests()[1]
	assert.Equal(t, "/v1/responses", sent.Path)
	for _, want := range []string{
		`"store":false`, `"reasoning.encrypted_content"`, `"strict":false`, `"encrypted_content":"sealed"`,
		`"function_call_output"`, `"input_image"`, `"instructions":"You are here."`,
	} {
		assert.Contains(t, string(sent.Body), want)
	}
}

func TestResponsesWithoutWhatCameWithAnAnswer(t *testing.T) {
	server := llmtest.New(t)
	server.Script(answerWith(`{"status":"completed",` + usage + `,"output":[]}`))
	_, err := responsesFor(t, server).Chat(t.Context(), llm.ChatRequest{
		Model: "gpt-6-luna", MaxOutput: 100,
		Messages: []llm.Message{
			{Role: llm.RoleUser, Text: "Look"},
			{Role: llm.RoleAssistant, Text: "Looking.", Calls: []llm.ToolCall{{ID: "call_1", Name: "photo_view", Arguments: []byte(`{}`)}}},
			{Role: llm.RoleTool, CallID: "call_1", Text: "Here."},
		},
	})
	require.NoError(t, err)
	body := string(server.Requests()[0].Body)
	assert.Contains(t, body, `{"type":"function_call","call_id":"call_1","name":"photo_view","arguments":"{}"}`)
	assert.Contains(t, body, `{"role":"assistant","content":"Looking."}`)
}

func TestResponsesAnswers(t *testing.T) {
	call := `{"type":"function_call","call_id":"call_1","name":"photo_view","arguments":"{}"}`
	tests := []struct {
		name   string
		body   string
		finish llm.Finish
		fails  bool
	}{
		{"cut off, so the call is not run", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},` + usage + `,"output":[` + call + `]}`, llm.FinishLength, false},
		{"filtered", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},` + usage + `,"output":[]}`, llm.FinishRefused, false},
		{"refused", `{"status":"completed",` + usage + `,"output":[{"type":"message","content":[{"type":"refusal","refusal":"No."}]}]}`, llm.FinishRefused, false},
		{"failed", `{"status":"failed","error":{"code":"server_error","message":"x"},` + usage + `,"output":[]}`, "", true},
		{"no status", `{` + usage + `,"output":[]}`, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := llmtest.New(t)
			server.Script(answerWith(tt.body))
			got, err := responsesFor(t, server).Chat(t.Context(), llm.ChatRequest{
				Model: "gpt-6-luna", Tools: []llm.ToolSpec{tool}, MaxOutput: 100,
				Messages: []llm.Message{{Role: llm.RoleUser, Text: "Look"}},
			})
			if tt.fails {
				var failed *llm.Error
				require.ErrorAs(t, err, &failed)
				assert.Equal(t, llm.BadAnswer, failed.Kind)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.finish, got.Finish)
			assert.Empty(t, got.Calls)
		})
	}
}

func TestResponsesKeepTheKeyOut(t *testing.T) {
	text := `{"type":"message","content":[{"type":"output_text","text":"it is ` + marker + `"}]}`
	call := `{"type":"function_call","call_id":"call_1","name":"photo_view","arguments":"{\"a\":\"` + marker + `\"}"}`
	sealed := `{"type":"reasoning","encrypted_content":"` + marker + `"}`
	plain := `{"type":"function_call","call_id":"call_1","name":"photo_view","arguments":"{}"}`
	ask := func(output string) (llm.ChatResponse, error) {
		server := llmtest.New(t)
		server.Script(answerWith(`{"status":"completed",` + usage + `,"output":[` + output + `]}`))
		return responsesFor(t, server).Chat(t.Context(), llm.ChatRequest{
			Model: "gpt-6-luna", Tools: []llm.ToolSpec{tool}, MaxOutput: 100,
			Messages: []llm.Message{{Role: llm.RoleUser, Text: "Look"}},
		})
	}

	got, err := ask(text)
	require.NoError(t, err)
	assert.NotContains(t, got.Text, marker)
	assert.Empty(t, got.Extra)

	got, err = ask(call)
	require.Error(t, err, "what came holds the key, so it can't go back")
	assert.Empty(t, got.Calls)

	_, err = ask(sealed + "," + plain)
	require.Error(t, err)
}

func TestResponsesWithoutAnIDIsWrittenAgain(t *testing.T) {
	server := llmtest.New(t)
	server.Script(answerWith(`{"status":"completed",` + usage +
		`,"output":[{"type":"function_call","call_id":"","name":"photo_view","arguments":"{}"}]}`))
	got, err := responsesFor(t, server).Chat(t.Context(), llm.ChatRequest{
		Model: "gpt-6-luna", Tools: []llm.ToolSpec{tool}, MaxOutput: 100,
		Messages: []llm.Message{{Role: llm.RoleUser, Text: "Look"}},
	})
	require.NoError(t, err)
	require.Len(t, got.Calls, 1)
	assert.NotEmpty(t, got.Calls[0].ID)
	assert.Empty(t, got.Extra)
}
