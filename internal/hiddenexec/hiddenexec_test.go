package hiddenexec

import (
	"context"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// windowSafePrograms may be started with os/exec directly: they either never
// run on Windows or are not console programs.
var windowSafePrograms = map[string]bool{
	"open":     true, // macOS
	"diskutil": true, // macOS
	"xdg-open": true, // Linux
	"lsblk":    true, // Linux
	"explorer": true, // Windows GUI program
}

// windowSafeFiles may start a program whose name is not a literal.
var windowSafeFiles = map[string]bool{
	"internal/hiddenexec/hiddenexec.go": true, // the wrapper itself
	"internal/updater/updater.go":       true, // restarts CullSnap, a GUI program
}

func TestCommandContextBuildsCommand(t *testing.T) {
	cmd := CommandContext(context.Background(), "tool", "-a", "b c")
	if got := strings.Join(cmd.Args, "|"); got != "tool|-a|b c" {
		t.Fatalf("Args = %q", got)
	}
}

// TestNoVisibleConsoleLaunches scans every file compiled into the Windows build
// for direct os/exec launches, so it catches a regression from any platform.
func TestNoVisibleConsoleLaunches(t *testing.T) {
	root := filepath.Join("..", "..")
	buildCtx := build.Default
	buildCtx.GOOS, buildCtx.GOARCH, buildCtx.CgoEnabled = "windows", "amd64", false

	scanned := 0
	check := func(path string) error {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		match, err := buildCtx.MatchFile(filepath.Dir(path), filepath.Base(path))
		if err != nil || !match {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		scanned++
		if windowSafeFiles[filepath.ToSlash(rel)] {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, pos := range directLaunches(file) {
			t.Errorf("%s:%d starts a program with os/exec, which opens a console window on Windows; use hiddenexec.CommandContext",
				rel, fset.Position(pos).Line)
		}
		return nil
	}

	if err := check(filepath.Join(root, "main.go")); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return check(path)
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 20 {
		t.Fatalf("scanned only %d files; is the repository root wrong?", scanned)
	}
}

func TestDirectLaunches(t *testing.T) {
	tests := []struct {
		name, call string
		want       int
	}{
		{"variable program", `exec.Command(tool)`, 1},
		{"variable program with context", `exec.CommandContext(ctx, tool)`, 1},
		{"console program", `exec.Command("cmd", "/c", "start", tool)`, 1},
		{"GUI program", `exec.Command("explorer", tool)`, 0},
		{"wrapper", `hiddenexec.CommandContext(ctx, tool)`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package p\nfunc f() { _ = " + tt.call + " }\n"
			file, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(directLaunches(file)); got != tt.want {
				t.Fatalf("found %d launches, want %d", got, tt.want)
			}
		})
	}
}

// directLaunches returns the positions of exec.Command and exec.CommandContext
// calls whose program is not a literal listed in windowSafePrograms.
func directLaunches(file *ast.File) []token.Pos {
	var found []token.Pos
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, isIdent := sel.X.(*ast.Ident); !isIdent || pkg.Name != "exec" {
			return true
		}
		program := 0
		switch sel.Sel.Name {
		case "Command":
		case "CommandContext":
			program = 1
		default:
			return true
		}
		if len(call.Args) > program {
			if lit, isLit := call.Args[program].(*ast.BasicLit); isLit {
				if name, err := strconv.Unquote(lit.Value); err == nil && windowSafePrograms[name] {
					return true
				}
			}
		}
		found = append(found, call.Pos())
		return true
	})
	return found
}
