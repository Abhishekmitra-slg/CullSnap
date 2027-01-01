package toolserver

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeScope is a caller with no session behind it (design-agents.md 5.4).
type fakeScope struct {
	mu    sync.Mutex
	rules []permission.Rule
	ids   *actions.IDs
}

func (s *fakeScope) Caller() actions.Caller {
	return actions.Caller{ID: "c1", Kind: actions.Outside, Name: "Test"}
}
func (s *fakeScope) Check(context.Context) error         { return nil }
func (s *fakeScope) Place(context.Context) actions.Place { return actions.Place{IDs: s.ids} }
func (s *fakeScope) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

func (s *fakeScope) Rules(context.Context) ([]permission.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rules, nil
}

func (s *fakeScope) set(rules ...permission.Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules = rules
}

type echoParams struct {
	Text string `json:"text"`
}

type echoResult struct {
	Text string `json:"text"`
}

func (echoResult) Pictures() []actions.Image {
	return []actions.Image{{MIMEType: "image/png", Data: []byte("picture")}}
}

func testList(t *testing.T) *actions.List {
	t.Helper()
	echoed := actions.Define(actions.Spec{
		ID: "test.echo", Title: "Echo", Description: "Says it again.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(_ context.Context, _ *actions.Call, p echoParams) (echoResult, error) {
		return echoResult(p), nil
	})
	list, err := actions.NewList(echoed, actions.Closed("test.closed", "why"))
	require.NoError(t, err)
	return list
}

// connect speaks to the server the way an agent's bridge does, with one of the
// protocol's revisions.
func connect(t *testing.T, l *Listener, version string, changed func()) *mcp.ClientSession {
	t.Helper()
	conn, answer := dial(t, l, good(l))
	require.Equal(t, "ok\n", answer)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			if changed != nil {
				changed()
			}
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	session, err := client.Connect(ctx, &mcp.IOTransport{Reader: io.NopCloser(conn), Writer: conn},
		&mcp.ClientSessionOptions{ProtocolVersion: version})
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func toolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	result, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := []string{}
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestServerBothRevisions(t *testing.T) {
	for _, version := range []string{"2025-06-18", "2025-11-25", "2026-07-28"} {
		t.Run(version, func(t *testing.T) {
			scope := &fakeScope{ids: actions.NewIDs()}
			server, err := NewServer(context.Background(), testList(t), scope, "test")
			require.NoError(t, err)
			l := listen(t, shortDir(t), server.Handle)
			session := connect(t, l, version, nil)
			assert.Equal(t, version, session.InitializeResult().ProtocolVersion)

			assert.Equal(t, []string{"test_echo"}, toolNames(t, session))
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: "test_echo", Arguments: map[string]any{"text": "hello"},
			})
			require.NoError(t, err)
			require.False(t, result.IsError)
			require.Len(t, result.Content, 2)
			assert.JSONEq(t, `{"text":"hello"}`, result.Content[0].(*mcp.TextContent).Text)
			assert.Equal(t, []byte("picture"), result.Content[1].(*mcp.ImageContent).Data)

			result, err = session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: "test_echo", Arguments: map[string]any{"text": "a", "path": "/etc/passwd"},
			})
			require.NoError(t, err)
			require.True(t, result.IsError)
			assert.Contains(t, result.Content[0].(*mcp.TextContent).Text, "invalid_arguments")
		})
	}
}

func TestServerFollowsThePermissions(t *testing.T) {
	scope := &fakeScope{ids: actions.NewIDs()}
	server, err := NewServer(context.Background(), testList(t), scope, "test")
	require.NoError(t, err)
	l := listen(t, shortDir(t), server.Handle)
	changed := make(chan struct{}, 10)
	session := connect(t, l, "2025-11-25", func() { changed <- struct{}{} })
	require.Equal(t, []string{"test_echo"}, toolNames(t, session))

	off := permission.Rule{Origin: permission.Connection, CallerID: "c1", Group: permission.Lists}
	scope.set(off)
	// Before the list is brought up to date, the gate refuses already.
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "test_echo", Arguments: map[string]any{"text": "a"},
	})
	require.NoError(t, err)
	assert.True(t, result.IsError)

	require.NoError(t, server.Refresh(context.Background()))
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("the caller was not told that the tools changed")
	}
	assert.Empty(t, toolNames(t, session))

	scope.set()
	require.NoError(t, server.Refresh(context.Background()))
	assert.Equal(t, []string{"test_echo"}, toolNames(t, session))
}

// Closing the listener ends the connections of the server too.
func TestServerEndsWithTheListener(t *testing.T) {
	server, err := NewServer(context.Background(), testList(t), &fakeScope{ids: actions.NewIDs()}, "test")
	require.NoError(t, err)
	l, err := Listen(shortDir(t), server.Handle)
	require.NoError(t, err)
	session := connect(t, l, "2025-11-25", nil)
	require.Len(t, toolNames(t, session), 1)

	done := make(chan error, 1)
	go func() { done <- l.Close() }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return")
	}
}

func TestServerRunsFewCallsAtOnce(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	release := make(chan struct{})
	held := actions.Define(actions.Spec{
		ID: "test.held", Title: "Held", Description: "Waits.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(context.Context, *actions.Call, struct{}) (echoParams, error) {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		<-release
		mu.Lock()
		running--
		mu.Unlock()
		return echoParams{}, nil
	})
	list, err := actions.NewList(held)
	require.NoError(t, err)
	server, err := NewServer(context.Background(), list, &fakeScope{ids: actions.NewIDs()}, "test")
	require.NoError(t, err)
	l := listen(t, shortDir(t), server.Handle)
	// Two connections, because the bound is the caller's and not a connection's.
	sessions := []*mcp.ClientSession{connect(t, l, "2025-11-25", nil), connect(t, l, "2026-07-28", nil)}

	var calls sync.WaitGroup
	for i := range 20 {
		calls.Go(func() {
			result, err := sessions[i%2].CallTool(context.Background(), &mcp.CallToolParams{Name: "test_held"})
			assert.NoError(t, err)
			assert.False(t, result != nil && result.IsError)
		})
	}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return running
	}
	require.Eventually(t, func() bool { return count() == maxCalls }, 10*time.Second, 10*time.Millisecond)
	assert.Never(t, func() bool { return count() > maxCalls }, 200*time.Millisecond, 10*time.Millisecond)
	close(release)
	calls.Wait()
	assert.Equal(t, maxCalls, most)
}

// A read of a drive that does not answer must not hold the caller for ever, and
// what is left behind keeps its place until it returns.
func TestACallThatTakesTooLongIsLeftBehind(t *testing.T) {
	release := make(chan struct{})
	hang := actions.Define(actions.Spec{
		ID: "test.hang", Title: "Hang", Description: "Does not return.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(context.Context, *actions.Call, echoParams) (echoResult, error) {
		<-release
		return echoResult{}, nil
	})
	list, err := actions.NewList(hang)
	require.NoError(t, err)
	server, err := NewServer(context.Background(), list, &fakeScope{ids: actions.NewIDs()}, "1")
	require.NoError(t, err)
	server.limit = 20 * time.Millisecond

	request := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "test_hang", Arguments: []byte(`{"text":"a"}`)}}
	// One more than may run at once: the last waits for a place, and no longer.
	for range maxCalls + 1 {
		result, err := server.call("test_hang")(context.Background(), request)
		require.NoError(t, err)
		assert.True(t, result.IsError)
	}
	assert.Len(t, server.slots, maxCalls, "the calls still run")
	close(release)
	require.Eventually(t, func() bool { return len(server.slots) == 0 }, 5*time.Second, time.Millisecond)
}
