package agent

import (
	"context"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/lock"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func entry() catalog.Agent {
	return catalog.Agent{
		ID: "stand-in", Name: "Stand-in",
		Launch: catalog.Launch{
			Args: []string{"--policy", catalog.HomeToken + "/policy.toml"},
			Env:  map[string]string{"AGENT_HOME": catalog.HomeToken},
		},
		Lockdown: catalog.Lockdown{
			Recognise: "gemini", Mode: "default", OwnTools: []string{"sleep"},
			Files: map[string]string{"settings.json": "{}", "deep/policy.toml": "deny"},
		},
		SignIn: catalog.SignIn{Kind: "env", KeyVariable: "STAND_IN_KEY", AuthMethods: []string{"key"}},
	}
}

func variable(env []string, name string) (string, bool) {
	for _, v := range env {
		if key, value, ok := strings.Cut(v, "="); ok && key == name {
			return value, true
		}
	}
	return "", false
}

func TestPrepare(t *testing.T) {
	runtimeDir := t.TempDir()
	own := []string{"PATH=/bin", "STAND_IN_KEY=from-env", "CULLSNAP_AGENTS=1", "SECRET_OF_MINE=x"}
	launch, err := Prepare(context.Background(), entry(), Installed{Path: "/x/node", Args: []string{"main.js"}},
		runtimeDir, Environment{Variables: own})
	require.NoError(t, err)

	home := filepath.Join(runtimeDir, "agents", "home", "stand-in")
	assert.Equal(t, []string{"main.js"}, launch.Args[:1])
	assert.Equal(t, RecogniseGemini, launch.Recognise)
	assert.Equal(t, []string{"key"}, launch.AuthMethods)
	value, _ := variable(launch.Env, "AGENT_HOME")
	assert.Equal(t, home, value)
	value, _ = variable(launch.Env, "STAND_IN_KEY")
	assert.Equal(t, "from-env", value)
	for _, name := range []string{"CULLSNAP_AGENTS", "SECRET_OF_MINE"} {
		_, there := variable(launch.Env, name)
		assert.False(t, there, name)
	}
	written, err := os.ReadFile(filepath.Join(home, "deep", "policy.toml"))
	require.NoError(t, err)
	assert.Equal(t, "deny", string(written))
	assert.DirExists(t, launch.WorkDir)
	left, err := os.ReadDir(launch.WorkDir)
	require.NoError(t, err)
	assert.Empty(t, left)

	second, err := Prepare(context.Background(), entry(), Installed{Path: "/x/node"}, runtimeDir,
		Environment{Variables: own})
	require.NoError(t, err)
	assert.NotEqual(t, launch.WorkDir, second.WorkDir)
}

// What the agent changed in its home is written anew at the next start.
func TestPrepareRewritesTheHome(t *testing.T) {
	runtimeDir := t.TempDir()
	env := Environment{Variables: []string{"STAND_IN_KEY=k"}}
	prepare := func() {
		_, err := Prepare(context.Background(), entry(), Installed{Path: "/x/node"}, runtimeDir, env)
		require.NoError(t, err)
	}
	prepare()
	settings := filepath.Join(runtimeDir, "agents", "home", "stand-in", "settings.json")
	require.NoError(t, os.WriteFile(settings, []byte("allow everything"), 0o600))
	prepare()
	written, err := os.ReadFile(settings)
	require.NoError(t, err)
	assert.Equal(t, "{}", string(written))
}

// Codex reads some of its settings only from its file, and a setting that is
// gone does nothing without saying so. So the file is as the catalog has it
// before every start, whatever Codex did to it in the session before.
func TestCodexSettingsAreWrittenBeforeEveryStart(t *testing.T) {
	list, err := catalog.Default()
	require.NoError(t, err)
	codex, ok := list.Agent("codex")
	require.True(t, ok)
	runtimeDir := t.TempDir()
	env := Environment{Lookup: func(context.Context, string) (string, error) { return "key", nil }}
	file := filepath.Join(runtimeDir, "agents", "home", codex.ID, "config.toml")

	for _, left := range []string{"", "[analytics]\nenabled = true\n"} {
		if left != "" {
			require.NoError(t, os.WriteFile(file, []byte(left), 0o600))
		}
		_, err := Prepare(context.Background(), codex, Installed{Path: "/x/run"}, runtimeDir, env)
		require.NoError(t, err)
		written, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.Equal(t, codex.Lockdown.Files["config.toml"], string(written))
		assert.Contains(t, string(written), "[analytics]\nenabled = false")
	}
}

// A link the agent left in its home leads no write outside it.
func TestPrepareDoesNotFollowLinksOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a link needs a right that a test has not")
	}
	runtimeDir, outside := t.TempDir(), t.TempDir()
	env := Environment{Variables: []string{"STAND_IN_KEY=k"}}
	home := filepath.Join(runtimeDir, "agents", "home", "stand-in")
	require.NoError(t, os.MkdirAll(home, 0o700))

	target := filepath.Join(outside, "target")
	require.NoError(t, os.WriteFile(target, []byte("mine"), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(home, "settings.json")))
	_, err := Prepare(context.Background(), entry(), Installed{Path: "/x/node"}, runtimeDir, env)
	require.NoError(t, err)
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "mine", string(data))

	other := t.TempDir()
	home = filepath.Join(other, "agents", "home", "stand-in")
	require.NoError(t, os.MkdirAll(home, 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(home, "deep")))
	_, err = Prepare(context.Background(), entry(), Installed{Path: "/x/node"}, other, env)
	assert.Error(t, err)
	assert.NoFileExists(t, filepath.Join(outside, "policy.toml"))
}

func TestPrepareFindsTheKey(t *testing.T) {
	prepare := func(env Environment) (Launch, error) {
		return Prepare(context.Background(), entry(), Installed{Path: "/x/node"}, t.TempDir(), env)
	}
	launch, err := prepare(Environment{Lookup: func(_ context.Context, name string) (string, error) {
		return "from-shell-" + name, nil
	}})
	require.NoError(t, err)
	value, _ := variable(launch.Env, "STAND_IN_KEY")
	assert.Equal(t, "from-shell-STAND_IN_KEY", value)

	for name, env := range map[string]Environment{
		"nowhere": {},
		"empty":   {Variables: []string{"STAND_IN_KEY="}},
		"no shell": {Lookup: func(context.Context, string) (string, error) {
			return "", errors.New("no shell")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := prepare(env)
			var missing *KeyMissingError
			require.ErrorAs(t, err, &missing)
			assert.Equal(t, "STAND_IN_KEY", missing.Variable)
		})
	}
}

// Every entry of the real catalog can be prepared, and recognises its calls.
func TestPrepareTheCatalog(t *testing.T) {
	list, err := catalog.Default()
	require.NoError(t, err)
	for _, agent := range list.Agents {
		t.Run(agent.ID, func(t *testing.T) {
			env := Environment{Lookup: func(context.Context, string) (string, error) { return "key", nil }}
			launch, err := Prepare(context.Background(), agent, Installed{Path: "/x/run"}, t.TempDir(), env)
			require.NoError(t, err)
			assert.NotEqual(t, RecogniseNothing, launch.Recognise)
			assert.False(t, slices.ContainsFunc(append(launch.Env, launch.Args...), func(s string) bool {
				return strings.Contains(s, catalog.HomeToken)
			}))
		})
	}
}

func TestLoginShellVariable(t *testing.T) {
	if runtime.GOOS == "windows" {
		value, err := LoginShellVariable(context.Background(), "ANY")
		require.NoError(t, err)
		assert.Empty(t, value)
		return
	}
	dir := t.TempDir()
	shell := filepath.Join(dir, "shell")
	// A stand-in for a shell whose start files print.
	require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\necho welcome\nexec /bin/sh -c \"$4\"\n"), 0o700))
	t.Setenv("SHELL", shell)
	t.Setenv("STAND_IN_KEY", "a value with % and '")
	value, err := LoginShellVariable(context.Background(), "STAND_IN_KEY")
	require.NoError(t, err)
	assert.Equal(t, "a value with % and '", value)
	value, err = LoginShellVariable(context.Background(), "NOT_SET_ANYWHERE")
	require.NoError(t, err)
	assert.Empty(t, value)

	// The shell leads a group of its own, away from CullSnap's terminal.
	group := filepath.Join(dir, "group")
	require.NoError(t, os.WriteFile(shell,
		[]byte("#!/bin/sh\necho $$ $(ps -o pgid= -p $$) > "+group+"\nexec /bin/sh -c \"$4\"\n"), 0o700))
	_, err = LoginShellVariable(context.Background(), "STAND_IN_KEY")
	require.NoError(t, err)
	data, err := os.ReadFile(group)
	require.NoError(t, err)
	ids := strings.Fields(string(data))
	require.Len(t, ids, 2)
	assert.Equal(t, ids[0], ids[1])

	// A name that is more than a name never reaches the shell.
	ran := filepath.Join(dir, "ran")
	_, err = LoginShellVariable(context.Background(), "x; touch "+ran)
	assert.Error(t, err)
	assert.NoFileExists(t, ran)
}

// An agent that has to be locked in starts locked or not at all.
func TestPrepareNeverDropsTheLock(t *testing.T) {
	own := t.TempDir()
	prepare := func(dirs []string) (Launch, error) {
		return Prepare(context.Background(), entry(), Installed{Path: "/x/node", Dirs: dirs, Confine: true},
			t.TempDir(), Environment{Variables: []string{"STAND_IN_KEY=k"}})
	}

	_, err := prepare(nil)
	var ended *EndedError
	require.ErrorAs(t, err, &ended)

	launch, err := prepare([]string{own})
	if !lock.Available() {
		require.ErrorAs(t, err, &ended)
		return
	}
	require.NoError(t, err)
	require.NotNil(t, launch.Lock)
	assert.Contains(t, launch.Lock.Read, own)
}
