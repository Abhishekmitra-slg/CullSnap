package app

import (
	"bytes"
	"context"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/trace"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newConnectedApp has one folder open with one photo.
func newConnectedApp(t *testing.T) (a *App, config string) {
	t.Helper()
	return newConnectedAppWith(t, func(*App) {})
}

// newConnectedAppWith lets a test change the app before it listens.
func newConnectedAppWith(t *testing.T, before func(*App)) (a *App, config string) {
	t.Helper()
	t.Setenv(pipe.Switch, "1")
	// Short: the socket lies below it.
	data, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(data) })
	t.Setenv("CULLSNAP_DATA_DIR", data)

	a = photoInfoApp(t)
	dir := t.TempDir()
	file, err := os.ReadFile(detailsJPEG(t, "one.jpg"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "one.jpg"), file, 0o600))
	a.PathAllowed = func(string) bool { return true }
	a.FolderAllowed = func(string) bool { return true }
	a.agents.shown.Store(dir)

	layout, err := a.layout()
	require.NoError(t, err)
	before(a)
	a.startConnections()
	t.Cleanup(func() { a.closeConnections(context.Background()) })
	require.NotNil(t, a.programs.manager)
	return a, layout.Config
}

// A program reaches the tools the way it will: through the pipe that `cullsnap`
// runs, over the socket, to the same list of actions.
func TestAProgramUsesTheToolsThroughThePipe(t *testing.T) {
	a, config := newConnectedApp(t)
	c, err := a.programs.manager.Create("Test", connect.Programs()[0], connect.ConsentVersion)
	require.NoError(t, err)

	toPipe, programOut := io.Pipe()
	programIn, fromPipe := io.Pipe()
	var said bytes.Buffer
	code := make(chan int, 1)
	go func() {
		code <- pipe.Run(config, c.ID, toPipe, fromPipe, &said)
		_ = fromPipe.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.IOTransport{Reader: programIn, Writer: programOut}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "photos_list"})
	require.NoError(t, err)
	require.False(t, result.IsError, "%v", result.Content)
	assert.Contains(t, result.Content[0].(*mcp.TextContent).Text, `"id"`)

	// The end of the app ends the program's pipe, and it says so.
	a.closeConnections(context.Background())
	select {
	case got := <-code:
		assert.Equal(t, pipe.ExitFailed, got)
	case <-ctx.Done():
		t.Fatal("the pipe did not end")
	}
	assert.Contains(t, said.String(), "ended the connection")

	var after bytes.Buffer
	assert.Equal(t, pipe.ExitNotRunning, pipe.Run(config, c.ID, &bytes.Buffer{}, io.Discard, &after))
}

// ask sends one call through a new pipe, as a script does: it writes and closes
// its end at once.
func ask(t *testing.T, config, id string) (answers string, code int) {
	t.Helper()
	calls := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"s","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"photos_list","arguments":{}}}`,
	}, "\n") + "\n"
	var out, said bytes.Buffer
	code = pipe.Run(config, id, strings.NewReader(calls), &out, &said)
	return out.String(), code
}

func TestAScriptGetsItsAnswersAndShutdownEndsTheRun(t *testing.T) {
	a, config := newConnectedApp(t)
	c, err := a.programs.manager.Create("Test", connect.Programs()[0], connect.ConsentVersion)
	require.NoError(t, err)

	answers, code := ask(t, config, c.ID)
	require.Equal(t, pipe.ExitDone, code)
	assert.Contains(t, answers, `"id":2`)

	runs, err := a.store.AIRuns(0, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Empty(t, runs[0].Outcome)

	a.Shutdown()
	runs, err = a.store.AIRuns(0, 10)
	require.NoError(t, err)
	assert.Equal(t, trace.OutcomeDone, runs[0].Outcome)
	_, code = ask(t, config, c.ID)
	assert.Equal(t, pipe.ExitNotRunning, code)
}

func TestOldRunsOfAProgramAreEnded(t *testing.T) {
	var later atomic.Bool
	a, config := newConnectedAppWith(t, func(a *App) {
		a.programs.every = 10 * time.Millisecond
		a.programs.now = func() time.Time {
			if later.Load() {
				return time.Now().Add(2 * time.Hour)
			}
			return time.Now()
		}
	})
	c, err := a.programs.manager.Create("Test", connect.Programs()[0], connect.ConsentVersion)
	require.NoError(t, err)
	_, code := ask(t, config, c.ID)
	require.Equal(t, pipe.ExitDone, code)

	later.Store(true)
	assert.Eventually(t, func() bool {
		runs, err := a.store.AIRuns(0, 10)
		return err == nil && len(runs) == 1 && runs[0].Outcome == trace.OutcomeDone
	}, 5*time.Second, 20*time.Millisecond)
}

// Startup itself downloads and probes too much to run here.
func TestStartupStartsTheConnections(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "app.go", nil, 0)
	require.NoError(t, err)
	var calls []string
	for _, decl := range file.Decls {
		if f, ok := decl.(*ast.FuncDecl); ok && f.Name.Name == "startup" {
			ast.Inspect(f, func(n ast.Node) bool {
				if s, ok := n.(*ast.SelectorExpr); ok {
					calls = append(calls, s.Sel.Name)
				}
				return true
			})
		}
	}
	assert.Contains(t, calls, "startConnections")
}

func TestConnectionsStayOffWithoutTheSwitch(t *testing.T) {
	t.Setenv(pipe.Switch, "")
	a := photoInfoApp(t)
	a.startConnections()
	assert.Nil(t, a.programs.manager)
	a.closeConnections(context.Background())
}
