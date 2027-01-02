package agent

import (
	"context"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/agent/proc"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Recognise names how an agent says that a call is one of CullSnap's tools.
type Recognise string

// The rules of the catalog. The empty one recognises nothing.
const (
	RecogniseNothing Recognise = ""
	RecogniseClaude  Recognise = "claude"
	RecogniseGemini  Recognise = "gemini"
	RecogniseCodex   Recognise = "codex"
)

// Launch is everything a Runner needs to start one agent.
type Launch struct {
	// Name is the agent's, for messages.
	Name string
	Path string
	Args []string
	// Env is the whole environment of the program.
	Env []string
	// WorkDir is an empty folder of this conversation's own, and RuntimeDir
	// CullSnap's.
	WorkDir    string
	RuntimeDir string

	Recognise   Recognise
	OwnTools    []string // the agent's tools that stay on and are harmless
	Mode        string
	SessionMeta map[string]any
	// AuthMethods are the only sign-in methods offered; AuthMethod is the one the
	// person chose now.
	AuthMethods []string
	AuthMethod  string
	Model       string // the person's choice; empty keeps the agent's default
	FirstStart  bool
	// Lock is what the program may reach of the person's files; nil runs it
	// without a lock of the system. The Runner adds what its tools need.
	Lock *lock.Rules
}

// KeyMissingError says that an agent which signs in with a key has none.
type KeyMissingError struct{ Variable string }

func (e *KeyMissingError) Error() string {
	return fmt.Sprintf("set %s for your account and restart CullSnap", e.Variable)
}

// Installed is the checked program of an installed or found agent.
type Installed struct {
	Path string
	Args []string
	// Dirs holds the folders of the program's own files, known for an agent that
	// CullSnap installed.
	Dirs []string
	// Confine says that the program starts inside the system's lock or not at
	// all, because the person was told that it is locked in.
	Confine bool
}

// Environment is what Prepare takes from the computer.
type Environment struct {
	// Variables are CullSnap's own, as os.Environ gives them.
	Variables []string
	// Lookup asks the person's login shell for a variable, because an app started
	// from the Dock does not have it. It may be nil.
	Lookup func(ctx context.Context, name string) (string, error)
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Prepare makes the launch of a catalog entry: the agent's own home with the
// files that switch its tools off, written anew each time, an empty working
// folder, and an environment built from nothing. The caller removes WorkDir when
// the conversation is over.
func Prepare(ctx context.Context, entry catalog.Agent, program Installed, runtimeDir string, env Environment) (Launch, error) {
	if !filepath.IsAbs(runtimeDir) {
		return Launch{}, fmt.Errorf("runtime folder %q is not absolute", runtimeDir)
	}
	home, err := writeHome(entry, runtimeDir)
	if err != nil {
		return Launch{}, err
	}
	// An assistant added by its command has no home: what its person typed stays.
	fill := func(s string) string {
		if home == "" {
			return s
		}
		return strings.ReplaceAll(s, catalog.HomeToken, home)
	}

	set := make(map[string]string, len(entry.Launch.Env)+1)
	for name, value := range entry.Launch.Env {
		set[name] = fill(value)
	}
	pass := slices.Clone(entry.Launch.PassEnv)
	if key := entry.SignIn.KeyVariable; entry.SignIn.Kind == "env" && key != "" {
		pass = append(pass, key)
		if err := addKey(ctx, key, env, set); err != nil {
			return Launch{}, err
		}
	}

	work := filepath.Join(runtimeDir, "agents", "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		return Launch{}, fmt.Errorf("failed to create the folder for conversations: %w", err)
	}
	work, err = os.MkdirTemp(work, "c-")
	if err != nil {
		return Launch{}, fmt.Errorf("failed to create the conversation's folder: %w", err)
	}

	var rules *lock.Rules
	if program.Confine {
		if len(program.Dirs) == 0 || !lock.Available() {
			return Launch{}, &EndedError{
				Reason: entry.Name + " could not be locked in, so it was not started",
				Err:    errors.New("the system's lock or the program's folders are missing"),
			}
		}
		// The system's folder for temporary files is outside the lock.
		tmp := filepath.Join(work, "tmp")
		if err := os.Mkdir(tmp, 0o700); err != nil {
			return Launch{}, fmt.Errorf("failed to create the folder for temporary files: %w", err)
		}
		set["TMPDIR"] = tmp
		rules = &lock.Rules{Read: slices.Clone(program.Dirs), Write: []string{work}}
		if home != "" {
			rules.Write = append(rules.Write, home)
		}
	}

	args := slices.Clone(program.Args)
	for i := range args {
		args[i] = fill(args[i])
	}
	return Launch{
		Name:        entry.Name,
		Path:        program.Path,
		Args:        args,
		Env:         proc.Environment(env.Variables, pass, set),
		WorkDir:     work,
		RuntimeDir:  runtimeDir,
		Recognise:   Recognise(entry.Lockdown.Recognise),
		OwnTools:    slices.Clone(entry.Lockdown.OwnTools),
		Mode:        entry.Lockdown.Mode,
		SessionMeta: maps.Clone(entry.Lockdown.SessionMeta),
		AuthMethods: slices.Clone(entry.SignIn.AuthMethods),
		Lock:        rules,
	}, nil
}

// addKey finds the key of an agent that signs in with one. CullSnap's own
// environment comes first and is passed through by name; else the login shell is
// asked. The key is never logged, shown or stored.
func addKey(ctx context.Context, name string, env Environment, set map[string]string) error {
	if !variableName.MatchString(name) {
		return fmt.Errorf("%q is not the name of a variable", name)
	}
	for _, variable := range env.Variables {
		key, value, ok := strings.Cut(variable, "=")
		if ok && value != "" && (key == name || runtime.GOOS == "windows" && strings.EqualFold(key, name)) {
			return nil
		}
	}
	if env.Lookup != nil {
		value, err := env.Lookup(ctx, name)
		if err != nil {
			logger.Log.Debug("agent: the login shell did not answer", slog.Any("error", err))
		}
		if value != "" {
			set[name] = value
			return nil
		}
	}
	return &KeyMissingError{Variable: name}
}

// writeHome writes the agent's own home, so that the person's servers, hooks and
// files stay out. It returns "" for an agent that needs none.
func writeHome(entry catalog.Agent, runtimeDir string) (string, error) {
	needed := len(entry.Lockdown.Files) > 0
	for _, value := range slices.Concat(slices.Collect(maps.Values(entry.Launch.Env)), entry.Launch.Args) {
		needed = needed || strings.Contains(value, catalog.HomeToken)
	}
	if !needed {
		return "", nil
	}
	home := filepath.Join(runtimeDir, "agents", "home", entry.ID)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", fmt.Errorf("failed to create the agent's folder: %w", err)
	}
	// Opened as a root, so that a link the agent left in its home can't move a
	// write outside it.
	root, err := os.OpenRoot(home)
	if err != nil {
		return "", fmt.Errorf("failed to open the agent's folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	for name, content := range entry.Lockdown.Files {
		if err := writeFresh(root, filepath.FromSlash(name), content); err != nil {
			return "", fmt.Errorf("failed to write %s for the agent: %w", name, err)
		}
	}
	return home, nil
}

// writeFresh replaces a file, also one that the agent turned into a link.
func writeFresh(root *os.Root, name, content string) error {
	if dir := filepath.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return root.WriteFile(name, []byte(content), 0o600)
}
