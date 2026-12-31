package install

import (
	"bufio"
	"context"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/proc"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealAgents installs agents from the real registry and starts them, with no
// account. It runs their program, so CI runs it only in a job without any rights.
func TestRealAgents(t *testing.T) {
	if os.Getenv("CULLSNAP_TEST_AGENTS") == "" {
		t.Skip("set CULLSNAP_TEST_AGENTS=1 to download and start real agents")
	}
	c, err := catalog.Default()
	require.NoError(t, err)
	runtimeDir := t.TempDir()
	installer := New(c, runtimeDir)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	for _, id := range []string{"codex", "gemini"} {
		t.Run(id, func(t *testing.T) {
			agent, ok := c.Agent(id)
			require.True(t, ok)
			require.NoError(t, installer.Install(ctx, id, agent.Agreement.Version, nil))
			program, err := installer.Verify(ctx, id)
			require.NoError(t, err)

			send := start(t, &agent, program)
			result := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}`)
			require.Contains(t, result, "result")
			assert.InDelta(t, 1, result["result"].(map[string]any)["protocolVersion"], 0)

			if id == "gemini" {
				// Without a key it must give up rather than turn to a sign-in with
				// Google. Asked for that sign-in by name, 0.74.1 starts it even
				// though the settings enforce the key, so CullSnap must only ever
				// ask for the methods the catalog lists.
				refused := send(`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":` + quoted(t, t.TempDir()) + `,"mcpServers":[]}}`)
				require.Contains(t, refused, "error", "a session started without a key: %v", refused)
				assert.InDelta(t, -32000, refused["error"].(map[string]any)["code"], 0)
			}

			// The agent has not changed its own folder, so it starts again next time.
			_, err = installer.Verify(ctx, id)
			assert.NoError(t, err)
		})
	}
}

func quoted(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

// start runs the installed agent with its lockdown's files and environment, and
// returns a function that sends one request and reads the answer to it.
func start(t *testing.T, agent *catalog.Agent, program Program) func(string) map[string]any {
	t.Helper()
	home := t.TempDir()
	for name, content := range agent.Lockdown.Files {
		file := filepath.Join(home, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	}
	at := func(value string) string { return strings.ReplaceAll(value, catalog.HomeToken, home) }
	set := map[string]string{"HOME": home, "USERPROFILE": home}
	for name, value := range agent.Launch.Env {
		set[name] = at(value)
	}
	args := make([]string, len(program.Args))
	for i, arg := range program.Args {
		args[i] = at(arg)
	}
	var errOutput strings.Builder
	p, err := proc.Start(proc.Spec{
		Path: program.Path, Args: args, Dir: t.TempDir(), Stderr: &errOutput,
		Env: proc.Environment(os.Environ(), nil, set),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, p.Stop(5*time.Second))
		if t.Failed() {
			t.Log(errOutput.String())
		}
	})

	lines := make(chan string)
	ended := make(chan struct{})
	go func() {
		defer close(lines)
		reader := bufio.NewReader(p.Stdout)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			select {
			case lines <- line:
			case <-ended:
				return
			}
		}
	}()
	t.Cleanup(func() { close(ended) })

	return func(request string) map[string]any {
		var sent struct{ ID int }
		require.NoError(t, json.Unmarshal([]byte(request), &sent))
		_, err := io.WriteString(p.Stdin, request+"\n")
		require.NoError(t, err)
		timeout := time.After(time.Minute)
		for {
			select {
			case line, ok := <-lines:
				require.True(t, ok, "the agent closed its output")
				var answer map[string]any
				// Notifications and anything that is not JSON are not answers.
				if json.Unmarshal([]byte(line), &answer) == nil && answer["id"] == float64(sent.ID) {
					return answer
				}
			case <-timeout:
				t.Fatal("no answer")
			}
		}
	}
}
