package agentdocs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func repository(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	root, err := Root(dir)
	require.NoError(t, err)
	return root
}

func TestTheFilesForAgentsAreUpToDate(t *testing.T) {
	problems, err := Check(repository(t))
	require.NoError(t, err)
	for _, problem := range problems {
		t.Error(problem)
	}
}

// small is a repository in which everything is right.
func small() map[string]string {
	return map[string]string{
		"go.mod":                             "module cullsnap\n",
		"Makefile":                           "run dev generate:\n\tgo run .\n",
		".github/workflows/ci.yml":           "env:\n  GO_VERSION: '1.26.1'\n  NODE_VERSION: 22\njobs:\n  lint:\n    name: Lint\n# golangci-lint@v2.1.0 THRESHOLD=50\n",
		"frontend/package.json":              `{"scripts": {"lint": "eslint ."}}`,
		"frontend/src/grid/Grid.tsx":         "export const gridLayout = 1;\n",
		"internal/work/work.go":              "// Package work keeps work.\npackage work\n",
		"internal/moves/moves.go":            "// Package moves moves photos\n// aside.\n//\n// More.\npackage moves\n\nimport _ \"os/exec\"\n\nfunc PlanRejects() {}\n",
		"AGENTS.md":                          "[map](.agents/context/code-map.md) [facts](.agents/context/build-facts.md) [window](.agents/context/window.md)\n",
		"CLAUDE.md":                          "@AGENTS.md\n",
		"GEMINI.md":                          "@AGENTS.md\n",
		"CONTRIBUTING.md":                    "",
		".agents/context/window.md":          "`frontend/src/grid`\n",
		".agents/generated-files.json":       `[{"path": ".agents/context/", "by": "make dev"}]`,
		".agents/skills/cullsnap-a/SKILL.md": "---\nname: cullsnap-a\ndescription: Does a.\n---\n",
	}
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
		require.NoError(t, os.WriteFile(target, []byte(text), 0o644))
	}
}

func TestCheckFindsWhatFellBehind(t *testing.T) {
	tests := map[string]struct {
		file, text string
		want       string // part of the one problem, or nothing for none
	}{
		"nothing wrong":               {},
		"known path":                  {"CONTRIBUTING.md", "`internal/moves/moves.go` `internal/moves/` `internal/...` `internal/*/moves.go`", ""},
		"path below frontend":         {"CONTRIBUTING.md", "`src/grid`", ""},
		"path that is gone":           {"CONTRIBUTING.md", "`internal/gone`", "the path internal/gone"},
		"package of the library":      {"CONTRIBUTING.md", "`os/exec`", ""},
		"another module":              {"CONTRIBUTING.md", "`github.com/some/thing` `https://a.b/c` `~/.x/y`", ""},
		"file that is gone":           {"CONTRIBUTING.md", "`gone.go`", "the file gone.go"},
		"link that is gone":           {"CONTRIBUTING.md", "[x](gone.md#part)", "the file gone.md"},
		"link in code":                {"CONTRIBUTING.md", "`[x](<y>)`", ""},
		"known identifier":            {"CONTRIBUTING.md", "`gridLayout` `moves.PlanRejects`", ""},
		"identifier that is gone":     {"CONTRIBUTING.md", "`planEverything(x)`", "planEverything"},
		"name gone from its package":  {"CONTRIBUTING.md", "`moves.Grid`", "moves.Grid"},
		"made up":                     {"CONTRIBUTING.md", "`<name>_test.go` `internal/<feature>`", ""},
		"target":                      {"CONTRIBUTING.md", "```bash\nmake dev # not `make x`\n```\n", ""},
		"target that is gone":         {"CONTRIBUTING.md", "```bash\nmake gone\n```\n", "`make gone`"},
		"script that is gone":         {"CONTRIBUTING.md", "`cd frontend && npm run gone`", "`npm run gone`"},
		"variable that is gone":       {"CONTRIBUTING.md", "`CULLSNAP_GONE=1 go test`", "CULLSNAP_GONE"},
		"example in another language": {"CONTRIBUTING.md", "```go\nfunc madeUp_name() {}\n```\n", ""},
		"package without a comment":   {"internal/new/new.go", "package new\n", "internal/new has no package comment"},
		"new folder of the window":    {"frontend/src/new/a.ts", "", "frontend/src/new"},
		"file nobody finds":           {".agents/standards/lost.md", "", "no other file links to .agents/standards/lost.md"},
		"too long":                    {"AGENTS.md", small()["AGENTS.md"] + strings.Repeat("\n", 200), "keep it below"},
		"skill without description":   {".agents/skills/cullsnap-a/SKILL.md", "---\nname: cullsnap-a\n---\n", "must begin with"},
		"skill with another name":     {".agents/skills/cullsnap-a/SKILL.md", "---\nname: cullsnap-b\ndescription: b\n---\n", "must begin with"},
		"skill of somebody else":      {".agents/skills/b/SKILL.md", "", "a name that begins with cullsnap-"},
		"generated file that is gone": {".agents/generated-files.json", `[{"path": "gone/", "by": "x"}]`, "names gone/"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, small())
			if test.file != "" {
				write(t, root, map[string]string{test.file: test.text})
			}
			require.NoError(t, Write(root))
			problems, err := Check(root)
			require.NoError(t, err)
			if test.want == "" {
				assert.Empty(t, problems)
				return
			}
			require.Len(t, problems, 1)
			assert.Contains(t, problems[0], test.want)
		})
	}
}

func TestGeneratedFilesFollowTheCode(t *testing.T) {
	root := t.TempDir()
	write(t, root, small())
	require.NoError(t, Write(root))

	text, err := read(root, codeMap)
	require.NoError(t, err)
	assert.Contains(t, text, "- **internal/moves**: moves photos aside.\n")
	text, err = read(root, buildFacts)
	require.NoError(t, err)
	assert.Contains(t, text, "- Go: 1.26.1\n")
	assert.Contains(t, text, "- Lint\n")
	assert.Contains(t, text, "- `make dev`\n")

	t.Run("a changed source is noticed, and mended by writing again", func(t *testing.T) {
		write(t, root, map[string]string{"internal/moves/moves.go": "// Package moves does more.\npackage moves\n"})
		problems, err := Check(root)
		require.NoError(t, err)
		require.Len(t, problems, 1)
		assert.Contains(t, problems[0], codeMap+" is out of date")
		require.NoError(t, Write(root))
		problems, err = Check(root)
		require.NoError(t, err)
		assert.Empty(t, problems)
	})

	t.Run("the copy of a former skill goes, a developer's own stays", func(t *testing.T) {
		own := ".claude/skills/mine/SKILL.md"
		former := ".claude/skills/cullsnap-former/SKILL.md"
		write(t, root, map[string]string{own: "", former: ""})
		require.NoError(t, Write(root))
		assert.FileExists(t, filepath.Join(root, own))
		assert.NoFileExists(t, filepath.Join(root, former))
	})

	t.Run("line endings of Windows change nothing", func(t *testing.T) {
		text, err := read(root, codeMap)
		require.NoError(t, err)
		write(t, root, map[string]string{codeMap: strings.ReplaceAll(text, "\n", "\r\n")})
		problems, err := Check(root)
		require.NoError(t, err)
		assert.Empty(t, problems)
	})
}

// Hooks run on the computer of everyone who opens the repository with an agent.
// Whoever changes these files has to change this test too, where it is seen.
func TestHooksStartOnlyTheGuard(t *testing.T) {
	type hook struct {
		Type    string   `json:"type"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Timeout int      `json:"timeout"`
	}
	type matcher struct {
		Matcher string `json:"matcher"`
		Hooks   []hook `json:"hooks"`
	}
	type settings struct {
		Hooks map[string][]matcher `json:"hooks"`
	}
	tests := map[string]matcher{
		".claude/settings.json": {"Bash|Edit|Write|NotebookEdit", []hook{{
			"command", "node", []string{"${CLAUDE_PROJECT_DIR}/.agents/hooks/guard.mjs", "--can-ask"}, 10,
		}}},
		".codex/hooks.json": {"Bash|apply_patch", []hook{{
			"command", `node "$(git rev-parse --show-toplevel)/.agents/hooks/guard.mjs"`, nil, 10,
		}}},
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			text, err := read(repository(t), name)
			require.NoError(t, err)
			decoder := json.NewDecoder(strings.NewReader(text))
			decoder.DisallowUnknownFields() // such as permissions or variables
			var got settings
			require.NoError(t, decoder.Decode(&got))
			assert.Equal(t, settings{map[string][]matcher{"PreToolUse": {want}}}, got)
		})
	}
}
