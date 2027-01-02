package agentdocs

import (
	"cullsnap/internal/hiddenexec"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGuard(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("CI needs Node to test the hook for agents")
		}
		t.Skip("needs Node")
	}
	root := repository(t)
	bash := func(command string) map[string]any {
		return map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}, "cwd": root}
	}
	edit := func(path string) map[string]any {
		return map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": path}, "cwd": root}
	}
	patch := func(command string) map[string]any {
		return map[string]any{"tool_name": "apply_patch", "tool_input": map[string]any{"command": command}, "cwd": filepath.Join(root, "docs")}
	}
	tests := map[string]struct {
		input  any
		args   []string
		want   string // the decision, or nothing if the call goes through
		reason string
	}{
		"ordinary file":            {input: edit(filepath.Join(root, "main.go"))},
		"file elsewhere":           {input: edit(filepath.Join(root, "..", "frontend", "wailsjs", "a.ts"))},
		"generated file":           {input: edit(filepath.Join(root, "docs", "automation.md")), want: "deny", reason: "make generate"},
		"file in generated folder": {input: edit("frontend/wailsjs/go/app/App.d.ts"), want: "deny", reason: "scripts/wails.sh"},
		"patch of ordinary file":   {input: patch("*** Begin Patch\n*** Update File: index.md\n*** End Patch")},
		"patch of generated file":  {input: patch("*** Begin Patch\n*** Update File: index.md\n*** Update File: automation.md\n*** End Patch"), want: "deny", reason: "docs/automation.md"},
		"ordinary command":         {input: bash("go test ./internal/... && git push -u origin my-branch")},
		"ordinary commit":          {input: bash("git commit -m 'fix: x\n\nCo-Authored-By: Ann <ann@example.com>'")},
		"commit for an AI":         {input: bash("git add . && git commit -m 'fix: x\n\nCo-Authored-By: Claude <noreply@anthropic.com>'"), want: "deny", reason: "Co-Authored-By"},
		"search for such commits":  {input: bash("git log --grep 'Co-Authored-By: Claude'")},
		"gofumpt alone":            {input: bash("cd internal; gofumpt -w ."), want: "deny", reason: "golangci-lint fmt"},
		"gofumpt as a word":        {input: bash("grep gofumpt .golangci.yml")},
		"release without asking":   {input: bash("git push origin v2.0.0"), want: "deny", reason: "release"},
		"release with asking":      {input: bash("git tag v2.0.0 && git push origin v2.0.0"), args: []string{"--can-ask"}, want: "ask", reason: "release"},
		"all tags":                 {input: bash("git push --tags"), want: "deny", reason: "release"},
		"release on GitHub":        {input: bash("gh release create v2.0.0"), want: "deny", reason: "release"},
		"branch like a version":    {input: bash("git push origin feat/v2-design")},
		"release in quotes":        {input: bash(`git push origin "v1.2.3"`), want: "deny", reason: "release"},
		"release in single quotes": {input: bash(`git -C . push origin 'v1.2.3'`), want: "deny", reason: "release"},
		"short version":            {input: bash("git push origin v2"), want: "deny", reason: "release"},
		"version as a target":      {input: bash("git push origin HEAD:refs/tags/v2.0"), want: "deny", reason: "release"},
		"version on the next line": {input: bash("git push \\\n  origin v2.0"), want: "deny", reason: "release"},
		"release through the API":  {input: bash("gh api repos/a/b/releases -f tag_name=v2"), want: "deny", reason: "release"},
		"deleting through the API": {input: bash("gh api -X DELETE repos/a/b/releases/1"), want: "deny", reason: "release"},
		"tag through the API":      {input: bash("gh api repos/a/b/git/refs -f ref=refs/tags/v2 -f sha=1"), want: "deny", reason: "release"},
		"branch through the API":   {input: bash("gh api repos/a/b/git/refs -f ref=refs/heads/x -f sha=1")},
		"reading releases":         {input: bash("gh api repos/a/b/releases --jq '.[0].tag_name'")},
		"reading releases by GET":  {input: bash("gh api -X GET repos/a/b/releases -f per_page=3")},
		"push, then a version":     {input: bash("git push origin main && echo v2")},
		"a very long line":         {input: bash(strings.Repeat("git push ", 20_000) + "v2"), want: "deny", reason: "release"},
		"not what it expects":      {input: "nonsense"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			input, err := json.Marshal(test.input)
			require.NoError(t, err)
			args := append([]string{filepath.Join(root, ".agents", "hooks", "guard.mjs")}, test.args...)
			command := hiddenexec.CommandContext(t.Context(), node, args...)
			command.Stdin = strings.NewReader(string(input))
			out, err := command.Output()
			require.NoError(t, err)
			if test.want == "" {
				assert.Empty(t, string(out))
				return
			}
			var answer struct {
				Output struct {
					Event    string `json:"hookEventName"`
					Decision string `json:"permissionDecision"`
					Reason   string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			require.NoError(t, json.Unmarshal(out, &answer))
			assert.Equal(t, "PreToolUse", answer.Output.Event)
			assert.Equal(t, test.want, answer.Output.Decision)
			assert.Contains(t, answer.Output.Reason, test.reason)
		})
	}
}
