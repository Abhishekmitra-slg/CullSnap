package boundaries

import (
	"cullsnap/internal/hiddenexec"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const internal = "cullsnap/internal/"

// kinds are the packages that own a kind of AI. A shared package imports none.
var kinds = []string{"scoring", "analysis", "vlm", "llm", "secrets", "budget", "outbound", "agent", "connect"}

// rule says what a package, with every package below it, must never import,
// directly or through another. A name forbids what is below it too.
type rule struct {
	of     string
	except []string
	never  []string
}

var rules = []rule{
	// CullSnap's own models reach no provider, no key and no money.
	{of: "scoring", never: []string{"llm", "budget", "secrets", "outbound", "agent", "connect"}},
	// What is known of analyzed photos is CullSnap's own. The types of the budget
	// come with the database, so they are not named here.
	{of: "analysis", never: []string{"llm", "secrets", "outbound", "agent", "connect"}},
	// What describing photos means is shared by both who do it.
	{of: "describe", except: []string{"describe/provider"}, never: kinds},
	{of: "describe/provider", never: []string{"vlm", "scoring", "analysis", "agent", "connect"}},
	{of: "vlm", never: []string{"llm", "budget", "secrets", "outbound", "agent", "connect"}},
	// A provider knows nothing of models here, of assistants or of actions.
	{of: "llm", never: []string{"vlm", "scoring", "agent", "actions", "connect"}},
	// A separate program can't reach a stored key or the budget through code,
	// nor CullSnap's own models.
	{of: "agent", except: []string{"agent/ownkey"}, never: []string{"llm", "budget", "secrets", "vlm", "scoring"}},
	{of: "connect", never: []string{"llm", "budget", "secrets", "vlm", "scoring", "agent/acp"}},
	// The sessions of assistants run separate programs and nothing else.
	{of: "assistant", never: []string{"llm", "budget", "secrets", "vlm", "scoring"}},
	{of: "actions", never: kinds},
	{of: "connection", never: kinds},
	// `cullsnap` starts for every call and must not open the app's data.
	{of: "connect/pipe", never: []string{"storage", "logger", "actions"}},
	{of: "permission", never: kinds},
	{of: "review", never: kinds},
	{of: "trace", never: kinds},
}

// mixed are the imports that break a rule today. Each goes when its package is
// split; the test fails for one that is no longer there, so that the list only
// shrinks.
var mixed = map[string][]string{}

// within reports whether name is the package or one below it.
func within(name, pkg string) bool {
	return name == pkg || strings.HasPrefix(name, pkg+"/")
}

// breaks returns what the package imports that a rule forbids it.
func breaks(name string, imports []string) []string {
	var found []string
	for _, r := range rules {
		if !within(name, r.of) || slices.ContainsFunc(r.except, func(e string) bool { return within(name, e) }) {
			continue
		}
		for _, imported := range imports {
			if slices.ContainsFunc(r.never, func(n string) bool { return within(imported, n) }) {
				found = append(found, imported)
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// dependencies returns every package of CullSnap with the packages of CullSnap
// that its code, without tests, is built with.
func dependencies(t *testing.T) map[string][]string {
	t.Helper()
	command := hiddenexec.CommandContext(t.Context(), "go", "list", "-json=ImportPath,Deps,Dir,GoFiles", internal+"...")
	out, err := command.Output()
	require.NoError(t, err)
	found := map[string][]string{}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var pkg struct {
			ImportPath string
			Deps       []string
			Dir        string
			GoFiles    []string
		}
		if err := decoder.Decode(&pkg); errors.Is(err, io.EOF) {
			return found
		} else {
			require.NoError(t, err)
		}
		readAgainWhenChanged(t, pkg.Dir, pkg.GoFiles)
		var own []string
		for _, dep := range pkg.Deps {
			if name, ok := strings.CutPrefix(dep, internal); ok {
				own = append(own, name)
			}
		}
		found[strings.TrimPrefix(pkg.ImportPath, internal)] = own
	}
}

// readAgainWhenChanged opens what go list read in its own process, so that a
// change there makes Go run the test again and not answer from its cache.
func readAgainWhenChanged(t *testing.T, dir string, files []string) {
	t.Helper()
	_, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, name := range files {
		_, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
	}
}

func TestTheKindsOfAIStayApart(t *testing.T) {
	packages := dependencies(t)
	// A list that came back short would pass everything.
	for _, known := range []string{"scoring", "llm", "agent/acp", "actions"} {
		require.Contains(t, packages, known)
	}
	for name, imports := range packages {
		assert.Equal(t, mixed[name], breaks(name, imports),
			"internal/%s imports another kind of AI, or an entry of mixed is no longer needed", name)
	}
	for name := range mixed {
		assert.Contains(t, packages, name)
	}
}

// The rules themselves: a check that found nothing would prove nothing.
func TestWhatBreaksARule(t *testing.T) {
	tests := map[string]struct {
		name    string
		imports []string
		want    []string
	}{
		"an assistant reaching a key":      {"agent/acp", []string{"secrets", "logger"}, []string{"secrets"}},
		"CullSnap's assistant may":         {"agent/ownkey", []string{"llm", "budget"}, nil},
		"a package below a forbidden one":  {"llm", []string{"agent/acp"}, []string{"agent/acp"}},
		"below a package with a rule":      {"llm/openaicompat", []string{"scoring"}, []string{"scoring"}},
		"a name that only starts the same": {"actions", []string{"budgeting"}, nil},
		"a connection may use the bridge":  {"connect", []string{"agent/bridge"}, nil},
		"a shared package":                 {"permission", []string{"vlm"}, []string{"vlm"}},
		"no rule":                          {"app", []string{"llm", "vlm"}, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, breaks(tc.name, tc.imports))
		})
	}
}
