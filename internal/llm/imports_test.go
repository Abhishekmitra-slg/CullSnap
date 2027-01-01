package llm_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestImportRules holds the packages of the AI features to who may use whom.
func TestImportRules(t *testing.T) {
	// allowed lists all the CullSnap packages that one may import.
	allowed := map[string][]string{
		"outbound":         {"logger"},
		"budget":           {"logger"},
		"secrets":          {"logger"},
		"llm":              {"secrets", "budget", "netguard", "logger"},
		"llm/openaicompat": {"llm", "budget", "secrets", "logger"},
		"llm/anthropic":    {"llm", "secrets", "logger"},
		"llm/providers":    {"llm", "llm/openaicompat", "llm/anthropic", "logger"},
		"llm/llmtest":      {"llm", "secrets"},
	}
	// must are those for which only the ban on app holds: they import more.
	must := []string{"vlm", "storage"}

	args := []string{"list", "-f", `{{.ImportPath}} {{join .Imports " "}}`}
	for name := range allowed {
		args = append(args, "cullsnap/internal/"+name)
	}
	for _, name := range must {
		args = append(args, "cullsnap/internal/"+name)
	}
	out, err := exec.CommandContext(context.Background(), "go", args...).Output()
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	require.Len(t, lines, len(allowed)+len(must))
	for _, line := range lines {
		fields := strings.Fields(line)
		name := strings.TrimPrefix(fields[0], "cullsnap/internal/")
		for _, imported := range fields[1:] {
			other, ours := strings.CutPrefix(imported, "cullsnap/internal/")
			if !ours {
				continue
			}
			assert.NotEqual(t, "app", other, "%s imports app", name)
			if list, limited := allowed[name]; limited {
				assert.True(t, slices.Contains(list, other), "%s may not import %s", name, other)
			}
		}
	}
}

// llm takes of budget only Money and Price.
func TestOnlyMoneyAndPriceFromBudget(t *testing.T) {
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "budget" {
					assert.Contains(t, []string{"Money", "Price", "USD"}, sel.Sel.Name, entry.Name())
				}
			}
			return true
		})
	}
}
