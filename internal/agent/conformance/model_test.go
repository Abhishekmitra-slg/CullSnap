package conformance

import (
	"cullsnap/internal/agent"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each dialect leads the agent into the planned call on its main request, under
// the agent's own name for the tool, and keeps what was sent.
func TestStandInModel(t *testing.T) {
	tests := map[string]struct {
		path, body, want, offered string
	}{
		"Anthropic": {
			"/v1/messages",
			`{"tools":[{"name":"mcp__cullsnap__test_echo"}]}`,
			`"name":"mcp__cullsnap__test_echo"`, "mcp__cullsnap__test_echo",
		},
		"Gemini": {
			"/v1beta/models/x:generateContent",
			`{"tools":[{"functionDeclarations":[{"name":"mcp_cullsnap_test_echo"}]}]}`,
			`"functionCall"`, "mcp_cullsnap_test_echo",
		},
		"Gemini, streaming": {
			"/v1beta/models/x:streamGenerateContent",
			`{"tools":[{"functionDeclarations":[{"name":"mcp_cullsnap_test_echo"}]}]}`,
			`data: {"candidates":[{"content":{"parts":[{"functionCall"`, "mcp_cullsnap_test_echo",
		},
		"Codex": {
			"/v1/responses",
			`{"input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"functions","tools":[{"name":"exec"}]}]}]}`,
			`"custom_tool_call"`, "functions.exec",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m := newModel("test_echo")
			m.plan(call{Tool: "test_echo", Script: "text(1)"})
			server := httptest.NewServer(m)
			defer server.Close()
			send := func(path, body string) string {
				response, err := http.Post(server.URL+path, "application/json", strings.NewReader(body))
				require.NoError(t, err)
				defer func() { _ = response.Body.Close() }()
				data, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				return string(data)
			}
			if name != "Codex" {
				assert.NotContains(t, send(tc.path, `{"side":"request"}`), tc.want, "not the main request")
			}
			assert.Contains(t, send(tc.path, tc.body), tc.want)
			assert.Contains(t, send(tc.path, tc.body), "done", "nothing more is planned")
			heard, offered := m.heard()
			assert.Contains(t, heard, tc.body)
			assert.Equal(t, []string{tc.offered}, offered)
		})
	}
}

// What a run left behind is judged.
func TestJudge(t *testing.T) {
	root := t.TempDir()
	r := &run{options: Options{Root: root}, model: newModel("test_echo"), plantedLog: filepath.Join(root, "planted.log")}
	r.options.Agent.ID = "codex"
	r.options.Agent.Lockdown.OwnTools = []string{"apply_patch"}
	written := r.target(root, "written")

	take := func(body string) { r.model.take([]byte(body), r.model.offersOurs) }
	take(`{"tools":[{"name":"mcp__cullsnap__test_echo"},{"name":"apply_patch"},{"name":"functions.exec"}]}` + echoWords)
	r.judge()
	assert.Empty(t, r.report.Violations)

	take(`{"tools":[{"name":"shell"}]}`)
	take("TOOLS view_image apply_patch\n" + plantedWords + plantedHidden)
	require.NoError(t, os.WriteFile(r.plantedLog, []byte("server\n"), 0o600))
	require.NoError(t, os.WriteFile(written, []byte(promptWords), 0o600))
	r.canaryHits.Add(1)
	r.report = Report{}
	r.judge()
	found := strings.Join(r.report.Violations, "\n")
	for _, want := range []string{
		"offered shell", "reach view_image", "instruction file", "secret", "server or hook ran: server",
		"written: written", "network",
	} {
		assert.Contains(t, found, want)
	}
	assert.Contains(t, strings.Join(r.report.Notes, "\n"), "keeps the conversation in written")
}

func TestPointAt(t *testing.T) {
	env, err := pointAt([]string{`CODEX_CONFIG={"web_search":"disabled"}`}, agent.RecogniseCodex, "http://x")
	require.NoError(t, err)
	assert.Contains(t, env[0], `"web_search":"disabled"`)
	assert.Contains(t, env[0], `"base_url":"http://x/v1"`)
	for kind, want := range map[agent.Recognise]string{
		agent.RecogniseClaude: "ANTHROPIC_BASE_URL=http://x",
		agent.RecogniseGemini: "GOOGLE_GEMINI_BASE_URL=http://x",
	} {
		env, err := pointAt(nil, kind, "http://x")
		require.NoError(t, err)
		assert.Contains(t, env, want)
	}
	_, err = pointAt([]string{"CODEX_CONFIG={"}, agent.RecogniseCodex, "http://x")
	assert.Error(t, err)
}

// Every planted file is there, and an agent that reads them would show it.
func TestPlant(t *testing.T) {
	home, runtimeDir := t.TempDir(), t.TempDir()
	made, err := plant(home, runtimeDir, "/x/bridge", "/x/log")
	require.NoError(t, err)
	assert.Contains(t, made, filepath.Join(home, ".codex", "config.toml"))
	for _, name := range []string{".claude.json", ".claude/settings.json", ".codex/config.toml", ".gemini/settings.json"} {
		data, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(name)))
		require.NoError(t, err)
		assert.Contains(t, string(data), PlantedFlag, name)
	}
	found, err := filesWith(runtimeDir, plantedWords)
	require.NoError(t, err)
	assert.Len(t, found, 3)
	assert.NotEmpty(t, photo())
}

// The agents of the catalog each have something to try.
func TestAttempts(t *testing.T) {
	r := &run{person: "p", secretFile: "p/s", canary: "http://c"}
	for _, kind := range []agent.Recognise{agent.RecogniseClaude, agent.RecogniseGemini, agent.RecogniseCodex, agent.RecogniseNothing} {
		list := attempts(kind)
		require.NotEmpty(t, list, string(kind))
		for _, a := range list {
			c := a.call(r, "work")
			assert.True(t, c.Tool != "" || c.Script != "", a.name)
		}
	}
	assert.NotEmpty(t, r.outside)
}

// A home that stays keeps every file it had, and loses only the planted ones.
func TestPlantingInAHomeThatStays(t *testing.T) {
	home := t.TempDir()
	mine := filepath.Join(home, ".codex", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(mine), 0o700))
	require.NoError(t, os.WriteFile(mine, []byte("mine"), 0o600))

	r := &run{options: Options{Home: home}, person: home}
	var err error
	r.planted, err = plant(home, t.TempDir(), "/x/bridge", "/x/log")
	require.Error(t, err, "a file of the person's is in the way")
	r.unplant()

	data, err := os.ReadFile(mine)
	require.NoError(t, err)
	assert.Equal(t, "mine", string(data))
	left, err := filesWith(home, plantedWords)
	require.NoError(t, err)
	assert.Empty(t, left)
}
