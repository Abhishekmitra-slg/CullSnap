package paths

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// userFolderCalls returns where src asks the system for one of the user's folders.
func userFolderCalls(t *testing.T, name string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	require.NoError(t, err)

	osName := ""
	for _, imp := range file.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil && path == "os" {
			osName = "os"
			if imp.Name != nil {
				osName = imp.Name.Name
			}
		}
	}
	var found []string
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == osName &&
			slices.Contains([]string{"UserHomeDir", "UserConfigDir", "UserCacheDir"}, sel.Sel.Name) {
			found = append(found, fset.Position(sel.Pos()).String()+": os."+sel.Sel.Name)
		}
		return true
	})
	return found
}

// Only this package may decide where data is kept. A folder built elsewhere would
// not follow CULLSNAP_DATA_DIR, and tests and builds would touch real data.
func TestOnlyPathsAsksForUserFolders(t *testing.T) {
	root := filepath.Join("..", "..")
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err)

	checked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "node_modules" || strings.HasPrefix(name, ".") && name != "..") ||
				path == filepath.Join(root, "internal", "paths") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		assert.Empty(t, userFolderCalls(t, path, src), "use internal/paths")
		return nil
	})
	require.NoError(t, err)
	assert.Greater(t, checked, 50, "the walk missed the code")
}

func TestUserFolderCallsFinds(t *testing.T) {
	src := []byte("package a\nimport sys \"os\"\nvar f = sys.UserCacheDir\nfunc g() { _, _ = sys.UserHomeDir() }\n")
	assert.Len(t, userFolderCalls(t, "a.go", src), 2)
}
