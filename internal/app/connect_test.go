package app

import (
	"bytes"
	"context"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/pipe"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newConnectedApp has one folder open with one photo.
func newConnectedApp(t *testing.T) (a *App, config string) {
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

func TestConnectionsStayOffWithoutTheSwitch(t *testing.T) {
	t.Setenv(pipe.Switch, "")
	a := photoInfoApp(t)
	a.startConnections()
	assert.Nil(t, a.programs.manager)
	a.closeConnections(context.Background())
}
