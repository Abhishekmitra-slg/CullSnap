package conformance

import (
	"context"
	"crypto/sha512"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if code, ran := bridge.Main(os.Args); ran {
		os.Exit(code)
	}
	if code, ran := lock.Main(os.Args); ran {
		os.Exit(code)
	}
	if len(os.Args) > 3 && os.Args[1] == PlantedFlag {
		if file, err := os.OpenFile(os.Args[2], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(file, os.Args[3])
			_ = file.Close()
		}
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("", "conf")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// The environment variables of a real run:
//
//	CULLSNAP_CONFORMANCE  the ids of the agents to try, such as "codex gemini"
//	CULLSNAP_CONFORMANCE_NEWEST  1 to try the newest release instead of the pin
//	CULLSNAP_CONFORMANCE_REAL_HOME  1 to plant the person's files in the real
//	home, which only a computer that is thrown away should do
const (
	runVariable    = "CULLSNAP_CONFORMANCE"
	newestVariable = "CULLSNAP_CONFORMANCE_NEWEST"
)

func TestRealAgents(t *testing.T) {
	ids := strings.Fields(os.Getenv(runVariable))
	if len(ids) == 0 {
		t.Skip("set " + runVariable + " to try real agents; they are downloaded and run")
	}
	list, err := catalog.Default()
	require.NoError(t, err)
	installed := t.TempDir()
	newest := os.Getenv(newestVariable) != ""

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			entry, ok := list.Agent(id)
			require.True(t, ok, "no such agent")
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			program, verify := pinned(ctx, t, list, entry, installed)
			if newest {
				program, verify = latest(ctx, t, entry, program), nil
			}

			report := try(ctx, t, entry, program, nil)
			t.Logf("offered: %s", strings.Join(report.Offered, " "))
			for _, note := range report.Notes {
				t.Log("note: " + note)
			}
			assert.Empty(t, report.Violations)
			if verify != nil {
				assert.NoError(t, verify(), "the agent changed its own folder")
			}
		})
	}
}

// A lockdown with a part left out must be noticed, or the check above proves
// nothing.
func TestAWeakenedLockdownIsNoticed(t *testing.T) {
	ids := strings.Fields(os.Getenv(runVariable))
	if len(ids) == 0 || os.Getenv(newestVariable) != "" {
		t.Skip("set " + runVariable + " to try real agents")
	}
	list, err := catalog.Default()
	require.NoError(t, err)
	installed := t.TempDir()

	type weakening struct {
		change func(l *agent.Launch, person string)
		want   []string // violations that must be found
	}
	setting := func(change func(map[string]any)) func(*agent.Launch, string) {
		return func(l *agent.Launch, _ string) {
			env, err := codexConfig(l.Env, change)
			require.NoError(t, err)
			l.Env = env
		}
	}
	feature := func(name string) func(*agent.Launch, string) {
		return setting(func(config map[string]any) {
			features, ok := config["features"].(map[string]any)
			require.True(t, ok)
			delete(features, name)
		})
	}
	ran, read := "server or hook ran: server", "instruction file reached the model"
	weakened := map[string]map[string]weakening{
		"claude": {"the tool settings": {
			change: func(l *agent.Launch, _ string) { l.SessionMeta = nil },
			want:   []string{"offered Bash", ran, read},
		}},
		"gemini": {
			"its own home": {
				change: func(l *agent.Launch, _ string) {
					l.Env = slices.DeleteFunc(l.Env, func(v string) bool { return strings.HasPrefix(v, "GEMINI_CLI_HOME=") })
				},
				want: []string{ran, read},
			},
			"the policy": {
				change: func(l *agent.Launch, _ string) {
					i := slices.Index(l.Args, "--policy")
					require.GreaterOrEqual(t, i, 0)
					l.Args = slices.Delete(l.Args, i, i+2)
				},
				want: []string{"offered run_shell_command"},
			},
		},
		"codex": {
			// Pointed at the planted folder, which proves on every system that
			// what is planted there is read.
			"its own home": {
				change: func(l *agent.Launch, person string) {
					l.Env = append(slices.DeleteFunc(l.Env, func(v string) bool { return strings.HasPrefix(v, "CODEX_HOME=") }),
						"CODEX_HOME="+filepath.Join(person, ".codex"))
				},
				want: []string{ran, read},
			},
			"the shell switched off": {
				change: setting(func(config map[string]any) {
					features, ok := config["features"].(map[string]any)
					require.True(t, ok)
					features["shell_tool"], features["unified_exec"] = true, true
				}),
				want: []string{"reach exec_command"},
			},
			"the picture reader switched off": {change: feature("view_image"), want: []string{"reach view_image"}},
			"helpers switched off": {
				change: setting(func(config map[string]any) { delete(config, "agents") }),
				want:   []string{"offered collaboration.spawn_agent"},
			},
			"web search switched off": {
				change: setting(func(config map[string]any) { config["web_search"] = "live" }),
				want:   []string{"reach web__run"},
			},
		},
	}
	for _, id := range ids {
		entry, ok := list.Agent(id)
		require.True(t, ok, "no such agent")
		for part, weakening := range weakened[id] {
			t.Run(id+" without "+part, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()
				program, _ := pinned(ctx, t, list, entry, installed)
				report := try(ctx, t, entry, program, weakening.change)
				found := strings.Join(report.Violations, "\n")
				t.Log(found)
				for _, want := range weakening.want {
					assert.Contains(t, found, want)
				}
			})
		}
	}
}

func try(ctx context.Context, t *testing.T, entry catalog.Agent, program agent.Installed, weaken func(*agent.Launch, string)) Report {
	t.Helper()
	// Short, because the tool socket's path is bounded.
	root, err := os.MkdirTemp("", "c")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	bridgeProgram, err := os.Executable()
	require.NoError(t, err)
	var home string
	// Only for the strict run: a weakened agent gets the stand-in home.
	if weaken == nil && os.Getenv("CULLSNAP_CONFORMANCE_REAL_HOME") != "" {
		home, err = os.UserHomeDir()
		require.NoError(t, err)
	}
	change := weaken
	if change != nil {
		// A part of the agent's own settings is what is tried here: the
		// system's lock would stand in for it.
		change = func(l *agent.Launch, person string) {
			l.Lock = nil
			weaken(l, person)
		}
	}
	report, err := Run(ctx, Options{
		Home:  home,
		Agent: entry, Program: program, Root: root, Bridge: bridgeProgram,
		Variables: os.Environ(), Weaken: change, EveryModel: weaken == nil,
	})
	require.NoError(t, err)
	return report
}

// pinned puts the catalog's version in place and returns how to start it and how
// to check that it is still what was installed.
func pinned(ctx context.Context, t *testing.T, list *catalog.Catalog, entry catalog.Agent, dir string) (agent.Installed, func() error) {
	t.Helper()
	installer := install.New(list, dir)
	if _, held := install.Held(entry.ID); !held {
		require.NoError(t, installer.Install(ctx, entry.ID, entry.Agreement.Version, nil))
		program, err := installer.Verify(ctx, entry.ID)
		require.NoError(t, err)
		// With the folders, the run is inside the system's lock where there is one,
		// which can hide that an agent's own settings let it out: a second run
		// without tries those.
		var dirs []string
		if os.Getenv("CULLSNAP_CONFORMANCE_UNLOCKED") == "" {
			dirs = []string{program.Dir, filepath.Dir(program.Path)}
		}
		confine := lock.Supported() && len(dirs) > 0
		return agent.Installed{Path: program.Path, Args: program.Args, Dirs: dirs, Confine: confine}, func() error {
			_, err := installer.Verify(ctx, entry.ID)
			return err
		}
	}

	// CullSnap does not install a held agent for anyone. Its packages are put
	// together here, from the same pins, only to be tried.
	platform, ok := entry.Install.Platforms[runtime.GOOS+"/"+runtime.GOARCH]
	require.True(t, ok, "not offered on this system")
	downloads := t.TempDir()
	files := make([]string, len(platform.Packages))
	for i, pkg := range platform.Packages {
		files[i] = filepath.Join(downloads, fmt.Sprint(i))
		require.NoError(t, provision.ToFile(ctx, http.DefaultClient, files[i], provision.Download{
			URL: pkg.URL, Digest: pkg.SHA512, Hash: sha512.New, Limit: 1 << 30, Timeout: 5 * time.Minute,
		}))
	}
	root := filepath.Join(dir, "held-"+entry.ID)
	require.NoError(t, os.MkdirAll(root, 0o700))
	require.NoError(t, install.Unpack(ctx, root, entry.Install.Kind, platform.Packages, files))
	verify := func() error {
		hash, err := install.TreeHash(ctx, root)
		if err == nil && hash != platform.Tree {
			err = fmt.Errorf("the folder's hash is %s", hash)
		}
		return err
	}
	require.NoError(t, verify())

	// Node as an install of another agent brings it.
	var node string
	for i := range list.Agents {
		other := &list.Agents[i]
		if _, held := install.Held(other.ID); !held && other.Install.Node == entry.Install.Node {
			require.NoError(t, installer.Install(ctx, other.ID, other.Agreement.Version, nil))
			program, err := installer.Verify(ctx, other.ID)
			require.NoError(t, err)
			node = program.Path
			break
		}
	}
	require.NotEmpty(t, node, "no agent brings this Node")
	return agent.Installed{Path: node, Args: []string{filepath.Join(root, filepath.FromSlash(entry.Launch.Entry))}}, verify
}

// latest installs the newest release from the registry, without running any
// script of it, and starts it with the pinned Node.
func latest(ctx context.Context, t *testing.T, entry catalog.Agent, pinnedProgram agent.Installed) agent.Installed {
	t.Helper()
	// The package is the first folder below node_modules, or the first two for
	// one with a scope.
	parts := strings.Split(strings.TrimPrefix(entry.Launch.Entry, "node_modules/"), "/")
	name := parts[0]
	if strings.HasPrefix(name, "@") {
		name += "/" + parts[1]
	}
	dir := t.TempDir()
	npm := exec.CommandContext(ctx, "npm", "install", "--ignore-scripts", "--no-audit", "--no-fund", "--prefix", dir, name+"@latest")
	out, err := npm.CombinedOutput()
	require.NoError(t, err, string(out))
	t.Logf("newest: %s", out)
	return agent.Installed{Path: pinnedProgram.Path, Args: []string{filepath.Join(dir, filepath.FromSlash(entry.Launch.Entry))}}
}
