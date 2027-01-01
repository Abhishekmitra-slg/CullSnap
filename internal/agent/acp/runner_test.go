package acp

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/agent/proc"
	"cullsnap/internal/agent/toolserver"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var logFile string

func TestMain(m *testing.M) {
	if code, ran := bridge.Main(os.Args); ran {
		os.Exit(code)
	}
	if mode := os.Getenv(fakeAgent); mode != "" {
		runFake(mode)
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("", "acp")
	if err != nil {
		panic(err)
	}
	logFile = filepath.Join(dir, "test.log")
	if err := logger.Init(logFile); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type scope struct{ ids *actions.IDs }

func (s scope) Caller() actions.Caller                           { return actions.Caller{ID: "fake", Kind: actions.Session} }
func (s scope) Check(context.Context) error                      { return nil }
func (s scope) Rules(context.Context) ([]permission.Rule, error) { return nil, nil }
func (s scope) Place(context.Context) actions.Place              { return actions.Place{IDs: s.ids} }

func (s scope) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

type echo struct {
	Text string `json:"text"`
}

// recorder is a Sink that keeps what it is told.
type recorder struct {
	mu      sync.Mutex
	text    strings.Builder
	calls   []agent.ToolCall
	refused []string
	plan    []agent.PlanEntry
	context []agent.ContextUsage
}

func (r *recorder) Text(chunk string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.text.Len() < 1<<20 {
		r.text.WriteString(chunk)
	}
}
func (r *recorder) Thought(string) {}
func (r *recorder) ToolCall(c agent.ToolCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
}

func (r *recorder) Plan(p []agent.PlanEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plan = p
}

func (r *recorder) Context(u agent.ContextUsage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.context = append(r.context, u)
}

func (r *recorder) Refused(title string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused = append(r.refused, title)
}

func (r *recorder) said() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.String()
}

// setup is one stand-in agent with a tool server of its own.
type setup struct {
	launch agent.Launch
	tools  agent.Tools
	sink   *recorder
	mark   string
}

func newSetup(t *testing.T, mode string, rule agent.Recognise) *setup {
	t.Helper()
	// Short, because the tool socket's path is bounded.
	dir, err := os.MkdirTemp("", "ac")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	echoed := actions.Define(actions.Spec{
		ID: "test.echo", Title: "Echo", Description: "Says it again.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(_ context.Context, _ *actions.Call, p echo) (echo, error) { return p, nil })
	list, err := actions.NewList(echoed)
	require.NoError(t, err)
	server, err := toolserver.NewServer(context.Background(), list, scope{actions.NewIDs()}, "test")
	require.NoError(t, err)
	listener, err := toolserver.Listen(dir, server.Handle)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, listener.Close()) })
	program, err := os.Executable()
	require.NoError(t, err)

	mark := filepath.Join(dir, "mark")
	return &setup{
		launch: agent.Launch{
			Name: "Stand-in", Path: program, WorkDir: dir, RuntimeDir: dir, Recognise: rule,
			Env: proc.Environment(os.Environ(), nil, map[string]string{
				fakeAgent: mode, fakeMark: mark,
				// The race detector would hold each of the many programs for a second at its end.
				"GORACE": "atexit_sleep_ms=0",
			}),
			AuthMethods: []string{"api-key", "chat-gpt"},
			OwnTools:    []string{"sleep", "list_mcp_resources"},
		},
		tools: agent.Tools{Server: listener.Spec(program), Asked: server.Asked()},
		sink:  &recorder{},
		mark:  mark,
	}
}

func (s *setup) start(t *testing.T) (agent.Conversation, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	conversation, err := Runner{Version: "test"}.Start(ctx, s.launch, s.tools, s.sink)
	if err == nil {
		t.Cleanup(func() { assert.NoError(t, conversation.Close(context.Background())) })
	}
	return conversation, err
}

func (s *setup) marks(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(s.mark)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func prompt(t *testing.T, c agent.Conversation, what string) (agent.Turn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return c.Prompt(ctx, []agent.Block{{Text: what}})
}

func ended(t *testing.T, c agent.Conversation, err error, reason string) {
	t.Helper()
	var over *agent.EndedError
	require.ErrorAs(t, err, &over)
	assert.Contains(t, over.Reason, reason)
	select {
	case <-c.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the program did not end")
	}
	_, again := prompt(t, c, "more")
	assert.ErrorAs(t, again, &over, "an ended conversation stays ended")
}

// Listing resources does nothing, so it may go on; no other tool of the
// server that Codex reports them under may.
func TestCodexListingResourcesGoesOn(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseCodex)
	c, err := s.start(t)
	require.NoError(t, err)
	_, err = prompt(t, c, "runs resources")
	require.NoError(t, err)
}

// The whole way, as each of the three adapters goes about CullSnap's tools.
func TestOurToolsAreUsed(t *testing.T) {
	for _, rule := range []agent.Recognise{agent.RecogniseClaude, agent.RecogniseGemini, agent.RecogniseCodex} {
		t.Run(string(rule), func(t *testing.T) {
			s := newSetup(t, "ok", rule)
			c, err := s.start(t)
			require.NoError(t, err)
			turn, err := prompt(t, c, "call "+string(rule))
			require.NoError(t, err)
			assert.Equal(t, agent.StopEndTurn, turn.Stop)
			assert.Equal(t, &agent.Usage{Input: 10, Output: 5, Total: 15}, turn.Usage)
			assert.Contains(t, s.sink.said(), `{"text":"from the tool"}`)
			if rule != agent.RecogniseClaude {
				assert.Contains(t, s.sink.said(), "asked: yes", "allowed once, not always")
			}
			assert.Empty(t, s.sink.refused)
			require.NotEmpty(t, s.sink.calls)
			assert.True(t, s.sink.calls[len(s.sink.calls)-1].Ours)
		})
	}
}

func TestAnythingElseIsRefused(t *testing.T) {
	for _, rule := range []agent.Recognise{agent.RecogniseClaude, agent.RecogniseGemini, agent.RecogniseCodex, agent.RecogniseNothing} {
		t.Run(string(rule), func(t *testing.T) {
			s := newSetup(t, "ok", rule)
			c, err := s.start(t)
			require.NoError(t, err)
			for _, what := range []string{"wants shell", "imitates"} {
				_, err := prompt(t, c, what)
				require.NoError(t, err, "a refused request does not end the conversation")
			}
			assert.Equal(t, "asked: noasked: no", s.sink.said())
			assert.Len(t, s.sink.refused, 2)
		})
	}
}

func TestAToolThatRanAnywayEndsTheConversation(t *testing.T) {
	tests := []struct {
		what string
		rule agent.Recognise
	}{
		{"runs own", agent.RecogniseClaude},
		{"runs other-server", agent.RecogniseCodex},
		{"runs read-resource", agent.RecogniseCodex},
		{"runs gemini", agent.RecogniseGemini},
		{"leaves", agent.RecogniseGemini},
	}
	for _, tc := range tests {
		t.Run(tc.what, func(t *testing.T) {
			s := newSetup(t, "ok", tc.rule)
			c, err := s.start(t)
			require.NoError(t, err)
			_, err = prompt(t, c, tc.what)
			ended(t, c, err, "used a tool of its own")
		})
	}
	t.Run("on an id that had permission", func(t *testing.T) {
		s := newSetup(t, "ok", agent.RecogniseCodex)
		c, err := s.start(t)
		require.NoError(t, err)
		_, err = prompt(t, c, "call codex")
		require.NoError(t, err)
		_, err = prompt(t, c, "runs reused")
		ended(t, c, err, "used a tool of its own")
	})
	t.Run("a harmless one does not", func(t *testing.T) {
		s := newSetup(t, "ok", agent.RecogniseCodex)
		c, err := s.start(t)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		turn, err := c.Prompt(ctx, []agent.Block{{Text: "runs sleep"}})
		require.NoError(t, err)
		assert.Equal(t, agent.StopEndTurn, turn.Stop)
	})
}

func TestCancel(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	answered := make(chan agent.Turn, 1)
	go func() {
		turn, err := prompt(t, c, "hang")
		assert.NoError(t, err)
		answered <- turn
	}()
	require.Eventually(t, func() bool { return s.sink.said() != "" }, 20*time.Second, 10*time.Millisecond)
	_, err = prompt(t, c, "more")
	assert.ErrorIs(t, err, agent.ErrBusy)
	c.Cancel()
	select {
	case turn := <-answered:
		assert.Equal(t, agent.StopCancelled, turn.Stop)
	case <-time.After(20 * time.Second):
		t.Fatal("the turn did not stop")
	}
	_, err = prompt(t, c, "still there")
	assert.NoError(t, err)
}

func TestAnAgentThatIgnoresCancelIsEnded(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = c.Prompt(ctx, []agent.Block{{Text: "deaf"}})
	ended(t, c, err, "did not stop")
}

func TestAnAgentThatGoesWrongMidTurn(t *testing.T) {
	for what, reason := range map[string]string{
		"exit":  "stopped unexpectedly",
		"flood": "sent more than CullSnap accepts",
		"child": "used a tool of its own (rm)",
	} {
		t.Run(what, func(t *testing.T) {
			// So that the flood need not be large.
			limit := maxTurnBytes
			maxTurnBytes = 8 << 20
			t.Cleanup(func() { maxTurnBytes = limit })
			s := newSetup(t, "ok", agent.RecogniseClaude)
			c, err := s.start(t)
			require.NoError(t, err)
			_, err = prompt(t, c, what)
			ended(t, c, err, reason)
		})
	}
}

func TestHostileTextIsCleaned(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	_, err = prompt(t, c, "hostile")
	require.NoError(t, err)
	assert.Equal(t, "a[2Jb", s.sink.said())
	require.Len(t, s.sink.calls, 1)
	title := s.sink.calls[0].Title
	assert.True(t, strings.HasPrefix(title, "line break"), title)
	assert.LessOrEqual(t, len(title), 310)
	assert.Equal(t, "do it", s.sink.plan[0].Content)
	require.Len(t, s.sink.context, 1)
	assert.Zero(t, s.sink.context[0].Used)
	require.NotNil(t, s.sink.context[0].Cost)
	assert.InDelta(t, 0.5, *s.sink.context[0].Cost, 1e-9)
}

func TestTurnsWithoutUsageAndWithAFailedService(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	turn, err := prompt(t, c, "nousage")
	require.NoError(t, err)
	assert.Nil(t, turn.Usage, "not reported is not zero")

	_, err = prompt(t, c, "fails")
	require.Error(t, err)
	var over *agent.EndedError
	assert.NotErrorAs(t, err, &over)
	_, err = prompt(t, c, "again")
	assert.NoError(t, err)
}

func TestNothingOfAPromptReachesTheLog(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	_, err = prompt(t, c, "garbage PRIVATE-WORDS")
	require.NoError(t, err)
	_, err = prompt(t, c, "OTHER-PRIVATE-WORDS")
	require.NoError(t, err)
	data, err := os.ReadFile(logFile)
	require.NoError(t, err)
	assert.Contains(t, string(data), "failed to parse", "the library did complain")
	assert.NotContains(t, string(data), "PRIVATE-WORDS")
	for _, variable := range s.tools.Server.Env {
		if variable.Name == bridge.SecretEnv {
			assert.NotContains(t, string(data), variable.Value)
		}
	}
}

func TestStartFailures(t *testing.T) {
	t.Run("a newer protocol", func(t *testing.T) {
		_, err := newSetup(t, "v2", agent.RecogniseClaude).start(t)
		var over *agent.EndedError
		require.ErrorAs(t, err, &over)
		assert.Contains(t, over.Reason, "newer protocol")
	})
	t.Run("no id for the session", func(t *testing.T) {
		_, err := newSetup(t, "noid", agent.RecogniseClaude).start(t)
		var over *agent.EndedError
		require.ErrorAs(t, err, &over)
		assert.Contains(t, over.Reason, "could not be started")
	})
	t.Run("the tools are left out", func(t *testing.T) {
		_, err := newSetup(t, "notools", agent.RecogniseClaude).start(t)
		var over *agent.EndedError
		require.ErrorAs(t, err, &over)
		assert.Contains(t, over.Reason, "did not connect to CullSnap's tools")
	})
	t.Run("the mode is refused", func(t *testing.T) {
		s := newSetup(t, "nomode", agent.RecogniseClaude)
		s.launch.Mode = "default"
		_, err := s.start(t)
		var over *agent.EndedError
		require.ErrorAs(t, err, &over)
		assert.Contains(t, over.Reason, "asking for permission")
	})
	t.Run("no such program", func(t *testing.T) {
		s := newSetup(t, "ok", agent.RecogniseClaude)
		s.launch.Path = filepath.Join(s.launch.RuntimeDir, "gone")
		_, err := s.start(t)
		var over *agent.EndedError
		require.ErrorAs(t, err, &over)
	})
}

func TestSignIn(t *testing.T) {
	s := newSetup(t, "signin", agent.RecogniseCodex)
	_, err := s.start(t)
	var signIn *agent.SignInError
	require.ErrorAs(t, err, &signIn)
	var ids []string
	for _, method := range signIn.Methods {
		ids = append(ids, method.ID)
		assert.NotContains(t, method.Name, "\x1b")
	}
	assert.Equal(t, []string{"api-key", "chat-gpt"}, ids, "only what the catalog lists")

	// An id that is not listed never reaches the agent, whoever sends it.
	s = newSetup(t, "signin", agent.RecogniseCodex)
	s.launch.AuthMethod = "oauth-personal"
	_, err = s.start(t)
	var over *agent.EndedError
	require.ErrorAs(t, err, &over)
	assert.False(t, has(s.marks(t), "authenticate oauth-personal"))

	s = newSetup(t, "signin", agent.RecogniseCodex)
	s.launch.AuthMethod = "chat-gpt"
	_, err = s.start(t)
	require.NoError(t, err)
	assert.True(t, has(s.marks(t), "authenticate chat-gpt"))
}

func TestLockdownReachesTheAgent(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	s.launch.Mode = "default"
	s.launch.SessionMeta = map[string]any{"claudeCode": map[string]any{"options": map[string]any{"tools": []any{}}}}
	s.launch.Model = "large"
	c, err := s.start(t)
	require.NoError(t, err)
	marks := s.marks(t)
	assert.True(t, has(marks, `meta {"claudeCode":{"options":{"tools":[]}}}`), marks)
	assert.True(t, has(marks, "mode default"), marks)
	assert.True(t, has(marks, "model large"), marks)

	models, _ := c.Models()
	assert.Equal(t, []agent.Model{{ID: "small", Name: "Small"}, {ID: "large", Name: "Large"}}, models)
	assert.Error(t, c.SetModel(context.Background(), "huge"))
}

// A hundred conversations leave no goroutine and no program behind.
func TestManyConversations(t *testing.T) {
	if testing.Short() {
		t.Skip("starts many programs")
	}
	s := newSetup(t, "ok", agent.RecogniseClaude)
	run := func() {
		c, err := Runner{Version: "test"}.Start(context.Background(), s.launch, s.tools, &recorder{})
		require.NoError(t, err)
		_, err = prompt(t, c, "hello")
		require.NoError(t, err)
		require.NoError(t, c.Close(context.Background()))
	}
	run()
	time.Sleep(time.Second)
	before := runtime.NumGoroutine()
	for range 100 {
		run()
	}
	assert.Eventually(t, func() bool { return runtime.NumGoroutine() <= before+5 }, 30*time.Second, 100*time.Millisecond,
		"goroutines before %d", before)
	// The records of running programs are gone with them.
	left, err := filepath.Glob(filepath.Join(s.launch.RuntimeDir, "*", "*.json"))
	require.NoError(t, err)
	assert.Empty(t, left)
}

// Updates that come around the answer that names the session are all taken, in
// their order, and the tripwire sees the ones that came first.
func TestUpdatesBeforeTheSessionIsKnown(t *testing.T) {
	s := newSetup(t, "early", agent.RecogniseClaude)
	_, err := s.start(t)
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return s.sink.said() == "before after" }, 20*time.Second, 10*time.Millisecond,
		s.sink.said())

	s = newSetup(t, "earlychild", agent.RecogniseClaude)
	c, err := s.start(t)
	// The start fails, or hands out a conversation that is already ending.
	var over *agent.EndedError
	if err != nil {
		require.ErrorAs(t, err, &over)
	} else {
		select {
		case <-c.Done():
		case <-time.After(20 * time.Second):
			t.Fatal("the program did not end")
		}
		over = c.Err()
	}
	require.NotNil(t, over)
	assert.Contains(t, over.Reason, "used a tool of its own")
}

func TestAToolReportedAfterTheAnswer(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseClaude)
	c, err := s.start(t)
	require.NoError(t, err)
	assert.Nil(t, c.Err())
	_, err = prompt(t, c, "late")
	require.NoError(t, err)
	select {
	case <-c.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the program did not end")
	}
	assert.Contains(t, c.Err().Reason, "used a tool of its own (rm)")
}

func TestSignInAskedAtThePrompt(t *testing.T) {
	s := newSetup(t, "ok", agent.RecogniseCodex)
	c, err := s.start(t)
	require.NoError(t, err)
	_, err = prompt(t, c, "signout")
	var signIn *agent.SignInError
	require.ErrorAs(t, err, &signIn)
	assert.Len(t, signIn.Methods, 2)
	select {
	case <-c.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the program did not end")
	}
}
