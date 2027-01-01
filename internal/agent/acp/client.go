package acp

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"log/slog"

	sdk "github.com/coder/acp-go-sdk"
)

// client is what the agent may call. Everything but updates and permission
// requests is refused: CullSnap offers no files, terminals or questions.
type client struct{ c *conversation }

var _ sdk.Client = (*client)(nil)

// SessionUpdate takes what the agent says. The library calls it in order.
func (h *client) SessionUpdate(_ context.Context, n sdk.SessionNotification) error {
	return safely.Do("agent update", func() error {
		c := h.c
		c.updates.Lock()
		defer c.updates.Unlock()
		switch {
		case c.sessionID() != "":
			c.handle(n)
		case len(c.early) < maxEarly:
			c.early = append(c.early, n)
		default:
			c.end(c.launch.Name+" sent more than CullSnap accepts", errTooMuch)
		}
		return nil
	})
}

// begin takes the session's id and handles what came before it was known.
func (c *conversation) begin(id sdk.SessionId) {
	c.updates.Lock()
	defer c.updates.Unlock()
	c.mu.Lock()
	c.session = id
	c.mu.Unlock()
	for i := range c.early {
		c.handle(c.early[i])
	}
	c.early = nil
}

// handle takes one update. c.updates is held.
func (c *conversation) handle(n sdk.SessionNotification) {
	u := n.Update
	if n.SessionId != c.sessionID() {
		c.foreign(u)
		return
	}
	switch {
	case u.AgentMessageChunk != nil:
		if text := u.AgentMessageChunk.Content.Text; text != nil {
			c.sink.Text(clean(text.Text))
		}
	case u.AgentThoughtChunk != nil:
		if text := u.AgentThoughtChunk.Content.Text; text != nil {
			c.sink.Thought(clean(text.Text))
		}
	case u.ToolCall != nil:
		c.toolCall(u.ToolCall)
	case u.ToolCallUpdate != nil:
		c.toolCallUpdate(u.ToolCallUpdate)
	case u.Plan != nil:
		entries := make([]agent.PlanEntry, 0, min(len(u.Plan.Entries), 100))
		for _, e := range u.Plan.Entries[:min(len(u.Plan.Entries), 100)] {
			entries = append(entries, agent.PlanEntry{
				Content: line(e.Content), Priority: line(string(e.Priority)), Status: line(string(e.Status)),
			})
		}
		c.sink.Plan(entries)
	case u.UsageUpdate != nil:
		usage := agent.ContextUsage{Used: max(u.UsageUpdate.Used, 0), Size: max(u.UsageUpdate.Size, 0)}
		if cost := u.UsageUpdate.Cost; cost != nil && cost.Amount >= 0 {
			usage.Cost, usage.CostCurrency = &cost.Amount, clip(clean(cost.Currency), 8)
		}
		c.sink.Context(usage)
	case u.ConfigOptionUpdate != nil:
		c.takeOptions(u.ConfigOptionUpdate.ConfigOptions)
	}
	// Kinds that are not known are ignored.
}

// foreign looks at an update of a session that CullSnap did not open. Adapters
// report their subagents that way, and what those do is not seen here, so a tool
// call there counts as a tool of the agent's own.
func (c *conversation) foreign(u sdk.SessionUpdate) {
	if c.launch.Recognise == agent.RecogniseNothing {
		return
	}
	switch {
	case u.ToolCall != nil:
		c.trip(line(u.ToolCall.Title))
	case u.ToolCallUpdate != nil:
		title, ok := u.ToolCallUpdate.Title.Value()
		if !ok {
			title = string(u.ToolCallUpdate.ToolCallId)
		}
		c.trip(line(title))
	}
}

// state returns what is known about a call, new for one not seen. c.mu is held.
func (c *conversation) state(id sdk.ToolCallId) *call {
	state, ok := c.calls[id]
	if !ok {
		if len(c.calls) >= maxCalls {
			clear(c.calls)
		}
		state = &call{}
		c.calls[id] = state
	}
	return state
}

// toolCall takes a new tool call. An id that was used before starts anew, so
// that a second call can't ride on an earlier one's permission.
func (c *conversation) toolCall(t *sdk.SessionUpdateToolCall) {
	c.mu.Lock()
	delete(c.calls, t.ToolCallId)
	state := c.state(t.ToolCallId)
	state.title, state.kind, state.status = line(t.Title), string(t.Kind), string(t.Status)
	if state.status == "" {
		state.status = "pending"
	}
	state.note(c.launch.Recognise, c.launch.OwnTools, seen{t.Meta, t.RawInput})
	c.report(t.ToolCallId, state)
}

func (c *conversation) toolCallUpdate(t *sdk.SessionToolCallUpdate) {
	c.mu.Lock()
	state := c.state(t.ToolCallId)
	if title, ok := t.Title.Value(); ok {
		state.title = line(title)
	}
	if kind, ok := t.Kind.Value(); ok {
		state.kind = string(kind)
	}
	if status, ok := t.Status.Value(); ok {
		state.status = string(status)
	}
	meta, _ := t.Meta.Value()
	input, _ := t.RawInput.Value()
	state.note(c.launch.Recognise, c.launch.OwnTools, seen{meta, input})
	c.report(t.ToolCallId, state)
}

// report tells the window about a call and lets the tripwire look at it. c.mu is
// held on entry and released here.
func (c *conversation) report(id sdk.ToolCallId, state *call) {
	tripped := !state.reported && trips(c.launch.Recognise, state)
	state.reported = state.reported || tripped
	told := agent.ToolCall{
		ID: clip(clean(string(id)), 200), Title: state.title, Kind: line(state.kind),
		Status: line(state.status), Ours: state.ours,
	}
	c.mu.Unlock()
	c.sink.ToolCall(told)
	if tripped {
		c.trip(told.Title)
	}
}

// RequestPermission answers for CullSnap: its own tools are allowed, because
// the gate decides about them anyway, and everything else is refused. Nothing is
// asked of the person, who could not judge it.
func (h *client) RequestPermission(_ context.Context, r sdk.RequestPermissionRequest) (response sdk.RequestPermissionResponse, err error) {
	response.Outcome = sdk.NewRequestPermissionOutcomeCancelled()
	err = safely.Do("agent permission", func() error {
		c := h.c
		if r.SessionId != c.sessionID() {
			return nil
		}
		meta, _ := r.ToolCall.Meta.Value()
		input, _ := r.ToolCall.RawInput.Value()
		c.mu.Lock()
		state := c.state(r.ToolCall.ToolCallId)
		if title, ok := r.ToolCall.Title.Value(); ok && state.title == "" {
			state.title = line(title)
		}
		request := seen{meta, input}
		// Claude's request carries the tool's name too.
		if c.launch.Recognise == agent.RecogniseClaude {
			state.note(c.launch.Recognise, c.launch.OwnTools, request)
		}
		ours := permitted(c.launch.Recognise, state, request, r.Meta)
		state.asked = true
		state.ours = state.ours || ours
		title := state.title
		c.mu.Unlock()

		want := sdk.PermissionOptionKindRejectOnce
		if ours {
			want = sdk.PermissionOptionKindAllowOnce
		}
		for _, option := range r.Options {
			if option.Kind == want {
				response.Outcome = sdk.NewRequestPermissionOutcomeSelected(option.OptionId)
				break
			}
		}
		if !ours {
			logger.Log.Info("agent: refused a permission", slog.String("agent", c.launch.Name), slog.String("tool", title))
			c.sink.Refused(title)
		}
		return nil
	})
	return response, err
}

// The rest of the protocol's requests. CullSnap told the agent that it has none
// of these.

func (h *client) ReadTextFile(context.Context, sdk.ReadTextFileRequest) (sdk.ReadTextFileResponse, error) {
	return sdk.ReadTextFileResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodFsReadTextFile)
}

func (h *client) WriteTextFile(context.Context, sdk.WriteTextFileRequest) (sdk.WriteTextFileResponse, error) {
	return sdk.WriteTextFileResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodFsWriteTextFile)
}

func (h *client) CreateTerminal(context.Context, sdk.CreateTerminalRequest) (sdk.CreateTerminalResponse, error) {
	return sdk.CreateTerminalResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodTerminalCreate)
}

func (h *client) KillTerminal(context.Context, sdk.KillTerminalRequest) (sdk.KillTerminalResponse, error) {
	return sdk.KillTerminalResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodTerminalKill)
}

func (h *client) TerminalOutput(context.Context, sdk.TerminalOutputRequest) (sdk.TerminalOutputResponse, error) {
	return sdk.TerminalOutputResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodTerminalOutput)
}

func (h *client) ReleaseTerminal(context.Context, sdk.ReleaseTerminalRequest) (sdk.ReleaseTerminalResponse, error) {
	return sdk.ReleaseTerminalResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodTerminalRelease)
}

func (h *client) WaitForTerminalExit(context.Context, sdk.WaitForTerminalExitRequest) (sdk.WaitForTerminalExitResponse, error) {
	return sdk.WaitForTerminalExitResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodTerminalWaitForExit)
}

func (h *client) CreateElicitation(context.Context, sdk.CreateElicitationRequest) (sdk.CreateElicitationResponse, error) {
	return sdk.CreateElicitationResponse{}, sdk.NewMethodNotFound(sdk.ClientMethodElicitationCreate)
}

func (h *client) CompleteElicitation(context.Context, sdk.CompleteElicitationNotification) error {
	return nil
}
