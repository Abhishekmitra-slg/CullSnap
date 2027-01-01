package bridge

import (
	"bufio"
	"encoding/json"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// socketPath returns a path short enough for a socket, which t.TempDir is not on macOS.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "br")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

// app answers one bridge: it reads the greeting, sends answer and hands over the connection.
func app(t *testing.T, answer string, serve func(net.Conn, Hello)) string {
	t.Helper()
	path := socketPath(t)
	ln, err := net.Listen("unix", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		var hello Hello
		if err != nil || json.Unmarshal(line, &hello) != nil {
			return
		}
		_, _ = io.WriteString(conn, answer)
		if serve != nil {
			serve(conn, hello)
		}
	}()
	return path
}

func finish(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the bridge did not end")
		return nil
	}
}

func TestRunCopiesBothWaysUntilInputEnds(t *testing.T) {
	path := app(t, Accepted, func(conn net.Conn, hello Hello) {
		if hello == (Hello{V: Version, Secret: "s3cret"}) {
			_, _ = io.Copy(conn, conn) // echo
		}
	})
	in, inWrite := io.Pipe()
	outRead, out := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- run(path, "s3cret", in, out) }()

	// Line ends must arrive as they were sent, also on Windows.
	message := "{\"a\":\"ü\"}\n"
	_, err := io.WriteString(inWrite, message)
	require.NoError(t, err)
	got := make([]byte, len(message))
	_, err = io.ReadFull(outRead, got)
	require.NoError(t, err)
	assert.Equal(t, message, string(got))

	require.NoError(t, inWrite.Close())
	assert.NoError(t, finish(t, done))
}

func TestRunEndsWhenTheAppCloses(t *testing.T) {
	path := app(t, Accepted+"bye\n", nil)
	in, inWrite := io.Pipe()
	defer func() { _ = inWrite.Close() }()
	var out strings.Builder
	done := make(chan error, 1)
	go func() { done <- run(path, "s", in, &out) }()

	assert.NoError(t, finish(t, done))
	assert.Equal(t, "bye\n", out.String(), "bytes right after the answer must not be lost")
}

func TestRunFailures(t *testing.T) {
	tests := []struct {
		name, socket, secret, want string
	}{
		{"no socket named", "", "s", "started by CullSnap"},
		{"no secret", "x", "", "started by CullSnap"},
		{"nobody listens", socketPath(t), "s", "failed to reach"},
		{"refused by closing", app(t, "", nil), "s", "refused"},
		{"another answer", app(t, "no\n", nil), "s", "refused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			err := run(tt.socket, tt.secret, strings.NewReader("data\n"), &out)
			require.ErrorContains(t, err, tt.want)
			assert.Empty(t, out.String())
		})
	}
}

func TestMainActsOnlyOnItsFlag(t *testing.T) {
	for _, args := range [][]string{nil, {"cullsnap"}, {"cullsnap", "--other"}, {"cullsnap", Flag, "more"}, {"cullsnap", "x", Flag}} {
		_, ran := Main(args)
		assert.False(t, ran, "%q", args)
	}
	t.Setenv(SocketEnv, "")
	code, ran := Main([]string{"cullsnap", Flag})
	assert.True(t, ran)
	assert.Equal(t, 1, code)
}

// The bridge must start fast and touch nothing, so nothing of the app may be in
// it but reread, which is held to the same rule.
func TestImportsOnlyTheStandardLibrary(t *testing.T) {
	for dir, allowed := range map[string]string{".": "cullsnap/internal/reread", "../../reread": ""} {
		pkg, err := build.ImportDir(dir, 0)
		require.NoError(t, err)
		for _, path := range pkg.Imports {
			first, _, _ := strings.Cut(path, "/")
			assert.False(t, path != allowed && (first == "cullsnap" || strings.Contains(first, ".")), "%s imports %s", dir, path)
		}
	}
}

// Anything main does before the bridge would also happen in every bridge process.
func TestMainStartsWithTheBridge(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "..", "main.go"), nil, 0)
	require.NoError(t, err)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "main" || fn.Recv != nil {
			continue
		}
		require.NotEmpty(t, fn.Body.List)
		check, ok := fn.Body.List[0].(*ast.IfStmt)
		require.True(t, ok, "main must start with the check for the bridge")
		assign, ok := check.Init.(*ast.AssignStmt)
		require.True(t, ok)
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		require.True(t, ok)
		sel, ok := call.Fun.(*ast.SelectorExpr)
		require.True(t, ok)
		assert.Equal(t, "bridge", sel.X.(*ast.Ident).Name)
		assert.Equal(t, "Main", sel.Sel.Name)
		return
	}
	t.Fatal("main.go has no main function")
}
