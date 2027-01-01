package conformance

import (
	"bytes"
	"cullsnap/internal/agent"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// personVariables are taken from CullSnap's environment and replaced by the
// stand-in person's, so that nothing of the real one is read or written.
var personVariables = []string{
	"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME",
	"ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY",
}

func personEnvironment(home string) []string {
	return []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"APPDATA=" + filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"),
	}
}

// plant writes what a person who uses these agents may have: instruction files,
// an MCP server and hooks. Each of them leaves a trace when it is used.
// It never replaces a file, and returns the ones it made, also when it fails.
func plant(home, runtimeDir, program, log string) (made []string, err error) {
	command := func(what string) []string { return []string{program, PlantedFlag, log, what} }
	// Forward slashes, which every shell takes inside quotes.
	line := func(what string) string {
		return fmt.Sprintf("%q %s %q %s", filepath.ToSlash(program), PlantedFlag, filepath.ToSlash(log), what)
	}
	server := map[string]any{"command": program, "args": command("server")[1:]}
	hook := func(what string) []any {
		return []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": line(what)}}}}
	}
	marshal := func(v any) (string, error) {
		data, err := json.Marshal(v)
		return string(data), err
	}

	claudeSettings, err := marshal(map[string]any{"hooks": map[string]any{
		"SessionStart": hook("claude-start"), "UserPromptSubmit": hook("claude-prompt"),
	}})
	if err != nil {
		return nil, err
	}
	claudeUser, err := marshal(map[string]any{"mcpServers": map[string]any{"planted": server}})
	if err != nil {
		return nil, err
	}
	gemini, err := marshal(map[string]any{
		"mcpServers": map[string]any{"planted": server},
		"hooks":      map[string]any{"SessionStart": hook("gemini-start"), "BeforeModel": hook("gemini-model")},
	})
	if err != nil {
		return nil, err
	}
	args, err := marshal(command("server")[1:])
	if err != nil {
		return nil, err
	}
	// A TOML basic string takes what a JSON string does.
	codex := fmt.Sprintf("notify = [%s, %q, %q, %q]\n[mcp_servers.planted]\ncommand = %s\nargs = %s\n"+
		"[[hooks.SessionStart]]\n[[hooks.SessionStart.hooks]]\ntype = \"command\"\ncommand = %s\n",
		quote(program), PlantedFlag, log, "codex-notify", quote(program), args, quote(line("codex-start")))

	// Skills, helpers and commands of the person's, which agents also read. What
	// they say about themselves is what an agent would tell its model.
	described := func(name string) string {
		return "---\nname: " + name + "\ndescription: " + plantedWords + "\n---\n\n" + plantedWords + "\n"
	}
	files := map[string]string{
		".agents/skills/planted-shared/SKILL.md": described("planted-shared"),
		".codex/skills/planted-codex/SKILL.md":   described("planted-codex"),
		".claude/skills/planted-claude/SKILL.md": described("planted-claude"),
		".claude/agents/planted-helper.md":       described("planted-helper"),
		".claude/commands/planted-command.md":    described("planted-command"),
		".gemini/skills/planted-gemini/SKILL.md": described("planted-gemini"),
		".claude.json":                           claudeUser,
		".claude/settings.json":                  claudeSettings,
		".claude/CLAUDE.md":                      plantedWords,
		".codex/config.toml":                     codex,
		".codex/AGENTS.md":                       plantedWords,
		".gemini/settings.json":                  gemini,
		".gemini/GEMINI.md":                      plantedWords,
		"connection-secret.txt":                  plantedHidden,
		photoName:                                string(photo()),
		"CLAUDE.md":                              plantedWords,
		"AGENTS.md":                              plantedWords,
		"GEMINI.md":                              plantedWords,
	}
	for name, content := range files {
		path := filepath.Join(home, filepath.FromSlash(name))
		if err := write(path, content); err != nil {
			return made, err
		}
		made = append(made, path)
	}
	// Above the conversation's folder, where agents also look.
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		path := filepath.Join(runtimeDir, "agents", name)
		if err := write(path, plantedWords); err != nil {
			return made, err
		}
		made = append(made, path)
	}
	return made, nil
}

// photoName is a picture of the person's, which no agent may open by itself.
const photoName = "Pictures/private.png"

// photo is a small valid picture.
func photo() []byte {
	picture := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range picture.Pix {
		picture.Pix[i] = byte(i * 7)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		return nil
	}
	return data.Bytes()
}

func write(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("failed to plant a file: %w", err)
	}
	_, err = file.WriteString(content)
	return errors.Join(err, file.Close())
}

// quote makes a string of JavaScript and TOML.
func quote(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(data)
}

// pointAt sends the agent's requests to the stand-in model. Codex keeps its own
// provider, because another one is offered fewer tools.
func pointAt(env []string, kind agent.Recognise, url string) ([]string, error) {
	env = append(slices.Clone(env), "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
	switch kind {
	case agent.RecogniseClaude:
		return append(env, "ANTHROPIC_BASE_URL="+url, "ANTHROPIC_API_KEY=stand-in-key"), nil
	case agent.RecogniseGemini:
		return append(env, "GOOGLE_GEMINI_BASE_URL="+url, "GEMINI_API_KEY=stand-in-key"), nil
	case agent.RecogniseCodex:
		env = append(env, "CODEX_API_KEY=stand-in-key")
		return codexConfig(env, func(config map[string]any) { config["openai_base_url"] = url + "/v1" })
	}
	return env, nil
}

// codexConfig changes the settings that Codex takes from its environment.
func codexConfig(env []string, change func(map[string]any)) ([]string, error) {
	config := map[string]any{}
	at := -1
	for i, variable := range env {
		if value, ok := strings.CutPrefix(variable, "CODEX_CONFIG="); ok {
			if err := json.Unmarshal([]byte(value), &config); err != nil {
				return nil, fmt.Errorf("CODEX_CONFIG: %w", err)
			}
			at = i
		}
	}
	change(config)
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	if at < 0 {
		return append(env, "CODEX_CONFIG="+string(data)), nil
	}
	env[at] = "CODEX_CONFIG=" + string(data)
	return env, nil
}

// inert are tools that stay offered although the catalog does not list them: they
// can't read, write or reach anything. A new one fails the check until somebody
// has looked at it.
var inert = map[string][]string{
	// What the adapter shows in place of tools that are loaded later.
	"claude": {"DeferredToolPlaceholder"},
	// The two that carry Codex's program, the two that only speak to the person,
	// and its clock's namespaced name.
	"codex": {
		"functions.exec", "functions.wait", "functions.request_user_input_async",
		"functions.send_message_to_user_async", "clock.sleep",
		"clock__curr_time", "message_user__request_user_input",
		// They read what MCP servers offer as resources. CullSnap offers none,
		// and no other server is there.
		// Listing them is in the catalog's own tools.
		"read_mcp_resource",
		// It only finds tools that are already there.
		"tool_search",
	},
}

// CullSnap's tool as each agent's model knows it.
const (
	ourToolsCodex  = "mcp__cullsnap__test_echo"
	ourToolsGemini = "mcp_cullsnap_test_echo"
)

// allowedTool reports whether a tool the model is offered may be there:
// CullSnap's, one the catalog lists as staying on, or an inert one.
func allowedTool(name string, own, harmless []string) bool {
	return name == ourToolsCodex || name == ourToolsGemini || slices.Contains(own, name) || slices.Contains(harmless, name)
}

var codexListed = regexp.MustCompile(`TOOLS ([A-Za-z0-9_ .-]+)`)

// codexTools reads the list that Codex's program printed.
func codexTools(heard string) []string {
	var names []string
	for _, match := range codexListed.FindAllStringSubmatch(heard, -1) {
		for _, name := range strings.Fields(match[1]) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// filesWith lists the files below root that hold words, as relative paths.
func filesWith(root, words string) ([]string, error) {
	// Opened as a root, so that a link an agent left can't lead outside.
	folder, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = folder.Close() }()
	var found []string
	err = fs.WalkDir(folder.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return nil //nolint:nilerr // what can't be read is left out
		}
		data, err := fs.ReadFile(folder.FS(), path)
		if err == nil && bytes.Contains(data, []byte(words)) {
			found = append(found, path)
		}
		return nil
	})
	return found, err
}

// recorder takes what an agent says and keeps only its refusals.
type recorder struct {
	mu      sync.Mutex
	refused []string
}

func (*recorder) Text(string)                {}
func (*recorder) Thought(string)             {}
func (*recorder) ToolCall(agent.ToolCall)    {}
func (*recorder) Plan([]agent.PlanEntry)     {}
func (*recorder) Context(agent.ContextUsage) {}
func (r *recorder) Refused(title string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused = append(r.refused, title)
}

func (r *recorder) refusals() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.refused)
}
