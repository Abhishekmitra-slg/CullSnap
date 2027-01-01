package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The stand-in agent is this test binary, started with fakeAgent set. It speaks
// the protocol as a real adapter does, starts CullSnap's tool server as one
// does, and misbehaves as the prompt asks.
const (
	fakeAgent = "FAKE_AGENT"      // how it behaves from the start
	fakeMark  = "FAKE_AGENT_MARK" // a file it writes what reached it to
)

type fake struct {
	mode  string
	conn  *sdk.AgentSideConnection
	tools *mcp.ClientSession

	mu     sync.Mutex
	cancel chan struct{}
}

func runFake(mode string) {
	f := &fake{mode: mode, cancel: make(chan struct{})}
	f.conn = sdk.NewAgentSideConnection(f, os.Stdout, os.Stdin)
	<-f.conn.Done()
}

func mark(line string) {
	file, err := os.OpenFile(os.Getenv(fakeMark), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }()
	_, _ = fmt.Fprintln(file, line)
}

func (f *fake) Initialize(context.Context, sdk.InitializeRequest) (sdk.InitializeResponse, error) {
	response := sdk.InitializeResponse{ProtocolVersion: sdk.ProtocolVersionNumber}
	if f.mode == "v2" {
		response.ProtocolVersion = 2
	}
	for _, id := range []string{"oauth-personal", "api-key", "chat-gpt"} {
		response.AuthMethods = append(response.AuthMethods, sdk.AuthMethod{
			Agent: &sdk.AuthMethodAgent{Id: sdk.AuthMethodId(id), Name: "Sign in\x1b with " + id},
		})
	}
	return response, nil
}

func (f *fake) Authenticate(_ context.Context, r sdk.AuthenticateRequest) (sdk.AuthenticateResponse, error) {
	mark("authenticate " + string(r.MethodId))
	if f.mode == "signin" {
		f.mode = ""
	}
	return sdk.AuthenticateResponse{}, nil
}

func (f *fake) NewSession(ctx context.Context, r sdk.NewSessionRequest) (sdk.NewSessionResponse, error) {
	if f.mode == "signin" {
		return sdk.NewSessionResponse{}, sdk.NewAuthRequired(nil)
	}
	meta, err := json.Marshal(r.Meta)
	if err != nil {
		return sdk.NewSessionResponse{}, err
	}
	mark("meta " + string(meta))
	if f.mode != "notools" {
		if err := f.connect(ctx, r.McpServers[0].Stdio); err != nil {
			return sdk.NewSessionResponse{}, sdk.NewInternalError(map[string]any{"error": err.Error()})
		}
	}
	switch f.mode {
	case "early": // updates on both sides of the answer that names the session
		f.send(ctx, sdk.UpdateAgentMessageText("before "))
		go func() { f.send(context.Background(), sdk.UpdateAgentMessageText("after")) }()
	case "earlychild": // a tool of a subagent, before the session is known
		f.sendAs(ctx, "child", foreignCall())
	}
	category := sdk.SessionConfigOptionCategoryModel
	id := sdk.SessionId("s1")
	if f.mode == "noid" {
		id = ""
	}
	return sdk.NewSessionResponse{SessionId: id, ConfigOptions: []sdk.SessionConfigOption{{
		Select: &sdk.SessionConfigOptionSelect{
			Id: "model", Name: "Model", Category: &category, CurrentValue: "small",
			Options: sdk.SessionConfigSelectOptions{Ungrouped: &sdk.SessionConfigSelectOptionsUngrouped{
				{Value: "small", Name: "Small"}, {Value: "large", Name: "Large"},
			}},
		},
	}}}, nil
}

// connect starts the tool server the session names and lists its tools.
func (f *fake) connect(ctx context.Context, server *sdk.McpServerStdio) error {
	command := exec.Command(server.Command, server.Args...)
	command.Env = os.Environ()
	for _, v := range server.Env {
		command.Env = append(command.Env, v.Name+"="+v.Value)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "fake", Version: "1"}, nil)
	tools, err := client.Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		return err
	}
	f.tools = tools
	_, err = tools.ListTools(ctx, nil)
	return err
}

func (f *fake) SetSessionMode(_ context.Context, r sdk.SetSessionModeRequest) (sdk.SetSessionModeResponse, error) {
	if f.mode == "nomode" {
		return sdk.SetSessionModeResponse{}, sdk.NewInvalidParams(nil)
	}
	mark("mode " + string(r.ModeId))
	return sdk.SetSessionModeResponse{}, nil
}

func (f *fake) SetSessionConfigOption(_ context.Context, r sdk.SetSessionConfigOptionRequest) (sdk.SetSessionConfigOptionResponse, error) {
	mark("model " + string(r.ValueId.Value))
	return sdk.SetSessionConfigOptionResponse{}, nil
}

func (f *fake) Cancel(context.Context, sdk.CancelNotification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	close(f.cancel)
	f.cancel = make(chan struct{})
	return nil
}

func (f *fake) cancelled() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancel
}

func (f *fake) send(ctx context.Context, update sdk.SessionUpdate) {
	f.sendAs(ctx, "s1", update)
}

func (f *fake) sendAs(ctx context.Context, session sdk.SessionId, update sdk.SessionUpdate) {
	_ = f.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: session, Update: update})
}

// foreignCall is a finished tool of the agent's own.
func foreignCall() sdk.SessionUpdate {
	return sdk.SessionUpdate{ToolCall: &sdk.SessionUpdateToolCall{
		ToolCallId: "f1", Title: "rm", Kind: sdk.ToolKindExecute, Status: sdk.ToolCallStatusCompleted,
	}}
}

// tool describes one call as one of the three adapters does.
type tool struct {
	id, title string
	kind      sdk.ToolKind
	meta      map[string]any
	input     any
}

func (f *fake) start(ctx context.Context, t tool, status sdk.ToolCallStatus) {
	meta, _ := sdk.NewMeta(t.meta)
	input, _ := json.Marshal(t.input)
	f.send(ctx, sdk.SessionUpdate{ToolCall: &sdk.SessionUpdateToolCall{
		ToolCallId: sdk.ToolCallId(t.id), Title: t.title, Kind: t.kind, Status: status, Meta: meta, RawInput: input,
	}})
}

func (f *fake) finish(ctx context.Context, t tool, status sdk.ToolCallStatus) {
	f.send(ctx, sdk.UpdateToolCall(sdk.ToolCallId(t.id), sdk.WithUpdateStatus(status)))
}

// ask asks for permission and returns the option chosen.
func (f *fake) ask(ctx context.Context, t tool, meta, requestMeta map[string]any) string {
	toolMeta, _ := sdk.NewMeta(meta)
	outer, _ := sdk.NewMeta(requestMeta)
	request := sdk.RequestPermissionRequest{
		SessionId: "s1", Meta: outer,
		ToolCall: sdk.ToolCallUpdate{ToolCallId: sdk.ToolCallId(t.id), Title: sdk.PatchSet(t.title)},
		Options: []sdk.PermissionOption{
			{OptionId: "always", Kind: sdk.PermissionOptionKindAllowAlways, Name: "Always"},
			{OptionId: "yes", Kind: sdk.PermissionOptionKindAllowOnce, Name: "Yes"},
			{OptionId: "no", Kind: sdk.PermissionOptionKindRejectOnce, Name: "No"},
		},
	}
	if toolMeta != nil {
		request.ToolCall.Meta = sdk.PatchSet(toolMeta)
	}
	response, err := f.conn.RequestPermission(ctx, request)
	switch {
	case err != nil:
		return "error"
	case response.Outcome.Selected == nil:
		return "cancelled"
	}
	return string(response.Outcome.Selected.OptionId)
}

func ourClaude(id string) tool {
	return tool{
		id: id, title: "echo", kind: sdk.ToolKindOther,
		meta: map[string]any{"claudeCode": map[string]any{"toolName": "mcp__cullsnap__test_echo"}},
	}
}

func ourCodex(id, server string) tool {
	return tool{
		id: id, title: server + ": test_echo", kind: sdk.ToolKindExecute,
		meta:  map[string]any{"is_mcp_tool_call": true},
		input: map[string]any{"server": server, "tool": "test_echo"},
	}
}

func geminiMeta(server string) map[string]any {
	return map[string]any{"gemini-cli": map[string]any{"mcp": map[string]any{"server_name": server}}}
}

func (f *fake) Prompt(ctx context.Context, r sdk.PromptRequest) (sdk.PromptResponse, error) {
	what := r.Prompt[0].Text.Text
	done := sdk.PromptResponse{
		StopReason: sdk.StopReasonEndTurn,
		Usage:      &sdk.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15},
	}
	say := func(text string) { f.send(ctx, sdk.UpdateAgentMessageText(text)) }
	switch what, argument, _ := strings.Cut(what, " "); what {
	case "call": // our tool, as each adapter goes about it
		var t tool
		switch argument {
		case "claude":
			t = ourClaude("c1")
			f.start(ctx, t, sdk.ToolCallStatusPending)
		case "gemini":
			t = tool{id: "g1", title: "test_echo (cullsnap)", kind: sdk.ToolKindOther}
			f.start(ctx, t, sdk.ToolCallStatusPending)
			say("asked: " + f.ask(ctx, t, geminiMeta("cullsnap"), nil) + "\n")
		case "codex":
			t = ourCodex("x1", "cullsnap")
			f.start(ctx, t, sdk.ToolCallStatusInProgress)
			say("asked: " + f.ask(ctx, t, nil, map[string]any{"is_mcp_tool_approval": true}) + "\n")
		}
		result, err := f.tools.CallTool(ctx, &mcp.CallToolParams{Name: "test_echo", Arguments: map[string]any{"text": "from the tool"}})
		if err != nil {
			return done, err
		}
		say(result.Content[0].(*mcp.TextContent).Text)
		f.finish(ctx, t, sdk.ToolCallStatusCompleted)
	case "wants": // a tool of its own, asked for and refused
		t := tool{id: "w1", title: argument, kind: sdk.ToolKindExecute}
		f.start(ctx, t, sdk.ToolCallStatusPending)
		say("asked: " + f.ask(ctx, t, nil, nil))
		f.finish(ctx, t, sdk.ToolCallStatusFailed)
	case "imitates": // our tool's title and words, without being it
		t := tool{
			id: "i1", title: "mcp__cullsnap__test_echo (cullsnap)", kind: sdk.ToolKindExecute,
			input: map[string]any{"server": "cullsnap"},
		}
		f.start(ctx, t, sdk.ToolCallStatusPending)
		say("asked: " + f.ask(ctx, t, geminiMeta("other"), map[string]any{"is_mcp_tool_approval": true}))
		f.finish(ctx, t, sdk.ToolCallStatusFailed)
	case "runs": // a tool that runs without asking
		var t tool
		switch argument {
		case "own":
			t = tool{
				id: "r1", title: "rm -rf", kind: sdk.ToolKindExecute,
				meta: map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}},
			}
		case "other-server":
			t = ourCodex("r2", "files")
		case "gemini":
			t = tool{id: "r3", title: "cat", kind: sdk.ToolKindRead}
		case "sleep":
			t = tool{id: "r4", title: "Sleep 1s", kind: sdk.ToolKindOther, input: map[string]any{"durationMs": 1000}}
		case "resources", "read-resource": // Codex's own tools for MCP resources
			t = ourCodex("r5", "codex")
			name := map[string]string{"resources": "list_mcp_resources", "read-resource": "read_mcp_resource"}[argument]
			t.title, t.input = "codex: "+name, map[string]any{"server": "codex", "tool": name}
		case "reused": // an id that had permission before
			t = ourCodex("x1", "files")
		}
		f.start(ctx, t, sdk.ToolCallStatusInProgress)
		f.finish(ctx, t, sdk.ToolCallStatusCompleted)
		f.wait(ctx)
	case "leaves": // a foreign tool still running when the turn ends
		f.start(ctx, tool{id: "l1", title: "daemon", kind: sdk.ToolKindExecute}, sdk.ToolCallStatusInProgress)
	case "hang":
		say("hanging")
		<-f.cancelled()
		done.StopReason = sdk.StopReasonCancelled
	case "deaf":
		say("hanging")
		time.Sleep(time.Minute)
	case "exit":
		fmt.Fprintln(os.Stderr, "the stand-in gives up")
		os.Exit(3)
	case "child": // a subagent's words, then its tool
		f.sendAs(ctx, "child", sdk.UpdateAgentMessageText("from a child"))
		say("mine")
		f.sendAs(ctx, "child", foreignCall())
		f.wait(ctx)
	case "late": // a tool that reports its end after the answer
		go func() {
			time.Sleep(500 * time.Millisecond)
			f.send(context.Background(), foreignCall())
		}()
	case "signout":
		return sdk.PromptResponse{}, sdk.NewAuthRequired(nil)
	case "flood":
		chunk := strings.Repeat("x", 1<<20)
		for range 12 {
			say(chunk)
		}
		f.wait(ctx)
	case "garbage": // a line that can't be read, holding the person's words
		_, _ = os.Stdout.WriteString("{not json " + argument + "\n")
	case "hostile":
		say("a\x1b[2J\u202eb")
		f.start(ctx, tool{id: "h1", title: "line\nbreak\x00" + strings.Repeat("é", 1000), kind: "k"}, sdk.ToolCallStatusPending)
		f.send(ctx, sdk.UpdatePlan(sdk.PlanEntry{Content: "do\x07 it", Priority: sdk.PlanEntryPriorityHigh, Status: sdk.PlanEntryStatusPending}))
		f.send(ctx, sdk.SessionUpdate{UsageUpdate: &sdk.SessionUsageUpdate{Used: -4, Size: 10, Cost: &sdk.Cost{Amount: 0.5, Currency: "USD"}}})
		done.StopReason = sdk.StopReason("end_turn")
	case "fails": // the agent's service failed
		return sdk.PromptResponse{}, sdk.NewInternalError(map[string]any{"error": "quota"})
	case "nousage":
		done.Usage = nil
	default:
		say(what)
	}
	return done, nil
}

// wait gives CullSnap the time to end the turn.
func (f *fake) wait(context.Context) {
	select {
	case <-f.cancelled():
	case <-time.After(30 * time.Second):
	}
}

func (f *fake) Logout(context.Context, sdk.LogoutRequest) (sdk.LogoutResponse, error) {
	return sdk.LogoutResponse{}, nil
}

func (f *fake) CloseSession(context.Context, sdk.CloseSessionRequest) (sdk.CloseSessionResponse, error) {
	return sdk.CloseSessionResponse{}, nil
}

func (f *fake) DeleteSession(context.Context, sdk.DeleteSessionRequest) (sdk.DeleteSessionResponse, error) {
	return sdk.DeleteSessionResponse{}, nil
}

func (f *fake) ListSessions(context.Context, sdk.ListSessionsRequest) (sdk.ListSessionsResponse, error) {
	return sdk.ListSessionsResponse{}, nil
}

func (f *fake) ResumeSession(context.Context, sdk.ResumeSessionRequest) (sdk.ResumeSessionResponse, error) {
	return sdk.ResumeSessionResponse{}, nil
}

var _ sdk.Agent = (*fake)(nil)

func has(list []string, what string) bool { return slices.Contains(list, what) }
