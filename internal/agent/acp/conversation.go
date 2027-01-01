package acp

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/proc"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/coder/acp-go-sdk"
)

// maxCalls bounds the tool calls remembered of one conversation.
const (
	maxCalls = 5000
	// maxEarly bounds the updates kept until the session's id is known.
	maxEarly = 1000
)

// conversation is one program and one session in it.
type conversation struct {
	launch  agent.Launch
	process *proc.Process
	conn    *sdk.ClientSideConnection
	meter   *meter
	stderr  *ring
	sink    agent.Sink

	methods []agent.AuthMethod // set by open, before the first prompt

	// updates orders the agent's updates: those that came before the session's id
	// was known are handled before any later one.
	updates sync.Mutex
	early   []sdk.SessionNotification

	busy atomic.Bool

	mu      sync.Mutex
	session sdk.SessionId // written once, with updates held too
	calls   map[sdk.ToolCallId]*call
	models  []agent.Model
	model   string
	modelID sdk.SessionConfigId
	cancel  chan struct{} // closed by Cancel; new for each turn
	ended   *agent.EndedError
	endOnce sync.Once
	ending  chan struct{} // closed when the end begins
	done    chan struct{} // closed when the program is gone
}

func newConversation(launch agent.Launch, process *proc.Process, stderr *ring, sink agent.Sink) *conversation {
	c := &conversation{
		launch: launch, process: process, stderr: stderr, sink: sink,
		meter:  &meter{r: process.Stdout, limit: maxTurnBytes},
		calls:  map[sdk.ToolCallId]*call{},
		ending: make(chan struct{}),
		done:   make(chan struct{}),
	}
	c.conn = sdk.NewClientSideConnection(&client{c}, process.Stdin, io.Reader(c.meter))
	c.conn.SetLogger(slog.New(quiet{logger.Log.Handler()}))
	go c.watch()
	return c
}

// watch ends the conversation when the program or the connection is gone.
func (c *conversation) watch() {
	select {
	case <-c.ending:
		return
	case <-c.process.Done():
	case <-c.conn.Done():
	}
	if c.meter.exceeded() {
		c.end(c.launch.Name+" sent more than CullSnap accepts", errTooMuch)
		return
	}
	logger.Log.Warn("agent: the program stopped", slog.String("agent", c.launch.Name),
		slog.Any("result", c.process.Err()), slog.Any("output", c.stderr.tail()))
	c.end(c.launch.Name+" stopped unexpectedly", c.process.Err())
}

// end ends the program. The first reason counts. It does not wait: Done says
// when the program is gone.
func (c *conversation) end(reason string, cause error) {
	c.endOnce.Do(func() {
		c.mu.Lock()
		c.ended = &agent.EndedError{Reason: reason, Err: cause}
		c.mu.Unlock()
		close(c.ending)
		go func() {
			defer close(c.done)
			if err := c.process.Stop(agent.CloseGrace); err != nil {
				logger.Log.Warn("agent: failed to end the program", slog.Any("error", err))
			}
		}()
	})
}

func (c *conversation) sessionID() sdk.SessionId {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

// Err says why the conversation is over, or nil while it runs.
func (c *conversation) Err() *agent.EndedError {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ended
}

// Done is closed when the conversation is over and its program is gone.
func (c *conversation) Done() <-chan struct{} { return c.done }

// Close ends the program and all it started.
func (c *conversation) Close(ctx context.Context) error {
	c.Cancel()
	c.end("The assistant was closed", nil)
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("failed to wait for the program's end: %w", ctx.Err())
	}
}

// Cancel asks the running turn to stop.
func (c *conversation) Cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		close(c.cancel)
		c.cancel = nil
	}
}

type answer struct {
	response sdk.PromptResponse
	err      error
}

// Prompt runs one turn. Cancelling ctx asks the agent to stop, as Cancel does.
func (c *conversation) Prompt(ctx context.Context, blocks []agent.Block) (agent.Turn, error) {
	if !c.busy.CompareAndSwap(false, true) {
		return agent.Turn{}, agent.ErrBusy
	}
	defer c.busy.Store(false)
	if ended := c.Err(); ended != nil {
		return agent.Turn{}, ended
	}
	content := make([]sdk.ContentBlock, 0, len(blocks))
	for _, block := range blocks {
		if block.Image != nil {
			content = append(content, image(block))
		} else {
			content = append(content, sdk.TextBlock(block.Text))
		}
	}
	cancelled := make(chan struct{})
	c.mu.Lock()
	c.cancel = cancelled
	c.mu.Unlock()
	c.meter.reset()

	// The request has a context of its own: a cancelled turn is asked to stop
	// by the protocol, and still answers.
	request, abandon := context.WithCancel(context.Background())
	defer abandon()
	answered := make(chan answer, 1)
	go func() {
		response, err := c.conn.Prompt(request, sdk.PromptRequest{SessionId: c.sessionID(), Prompt: content})
		answered <- answer{response, err}
	}()

	stop := ctx.Done()
	var grace <-chan time.Time
	for {
		select {
		case a := <-answered:
			return c.finish(a)
		case <-c.ending:
			return agent.Turn{}, c.Err()
		case <-stop:
		case <-cancelled:
		case <-grace:
			c.end(c.launch.Name+" did not stop when asked", nil)
			return agent.Turn{}, c.Err()
		}
		if grace == nil {
			stop, cancelled = nil, nil
			grace = time.After(agent.CancelGrace)
			c.notifyCancel(request)
		}
	}
}

// notifyCancel sends session/cancel without waiting: a program that stopped
// reading must not hold up the grace time.
func (c *conversation) notifyCancel(ctx context.Context) {
	go func() {
		if err := c.conn.Cancel(ctx, sdk.CancelNotification{SessionId: c.session}); err != nil {
			logger.Log.Debug("agent: failed to ask the turn to stop", slog.Any("error", err))
		}
	}()
}

// finish turns the agent's answer to a prompt into a Turn.
func (c *conversation) finish(a answer) (agent.Turn, error) {
	// A call of the agent's own that never reported its end counts at the end of
	// the turn.
	c.sweep()
	if ended := c.Err(); ended != nil {
		return agent.Turn{}, ended
	}
	if a.err != nil {
		select {
		case <-c.process.Done():
		case <-c.conn.Done():
		default:
			var request *sdk.RequestError
			if errors.As(a.err, &request) && request.Code == authRequired {
				// Some agents ask for the sign-in only now. The next one is a new
				// conversation.
				c.end(c.launch.Name+" needs you to sign in", nil)
				return agent.Turn{}, &agent.SignInError{Methods: c.methods}
			}
			if errors.As(a.err, &request) {
				// The agent's service failed, not the agent: the conversation stays.
				return agent.Turn{}, fmt.Errorf("%s: %s", c.launch.Name, line(request.Message))
			}
			return agent.Turn{}, fmt.Errorf("failed to prompt %s: %w", c.launch.Name, a.err)
		}
		<-c.ending
		return agent.Turn{}, c.Err()
	}
	turn := agent.Turn{Stop: agent.StopReason(line(string(a.response.StopReason)))}
	if u := a.response.Usage; u != nil {
		turn.Usage = &agent.Usage{Input: max(u.InputTokens, 0), Output: max(u.OutputTokens, 0), Total: max(u.TotalTokens, 0)}
	}
	return turn, nil
}

// sweep ends the conversation if a call that is not CullSnap's was left running
// without ever having asked.
func (c *conversation) sweep() {
	c.mu.Lock()
	var title string
	found := false
	for _, state := range c.calls {
		if c.launch.Recognise != agent.RecogniseNothing && !state.ours && !state.harmless && !state.asked &&
			state.status == "in_progress" {
			title, found = state.title, true
		}
	}
	c.mu.Unlock()
	if found {
		c.trip(title)
	}
}

// trip ends a conversation whose agent used a tool of its own. It only notices:
// it can't undo.
func (c *conversation) trip(title string) {
	logger.Log.Warn("agent: a tool that is not CullSnap's ran", slog.String("agent", c.launch.Name), slog.String("tool", title))
	c.end(fmt.Sprintf("%s used a tool of its own (%s). CullSnap ended the session", c.launch.Name, clip(title, 80)), nil)
}

// Models lists what the agent offers.
func (c *conversation) Models() ([]agent.Model, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.models), c.model
}

// SetModel chooses one of the offered models.
func (c *conversation) SetModel(ctx context.Context, id string) error {
	c.mu.Lock()
	config := c.modelID
	offered := slices.ContainsFunc(c.models, func(m agent.Model) bool { return m.ID == id })
	c.mu.Unlock()
	if !offered {
		return fmt.Errorf("%s does not offer the model %q", c.launch.Name, clip(id, 80))
	}
	response, err := c.conn.SetSessionConfigOption(ctx, sdk.SetSessionConfigOptionRequest{
		ValueId: &sdk.SetSessionConfigOptionValueId{
			SessionId: c.sessionID(), ConfigId: config, Value: sdk.SessionConfigValueId(id),
		},
	})
	if err != nil {
		return fmt.Errorf("failed to choose the model: %w", err)
	}
	c.takeOptions(response.ConfigOptions)
	return nil
}

// takeOptions reads the list of models from the agent's options.
func (c *conversation) takeOptions(options []sdk.SessionConfigOption) {
	for _, option := range options {
		s := option.Select
		if s == nil || s.Category == nil || *s.Category != sdk.SessionConfigOptionCategoryModel {
			continue
		}
		var choices []sdk.SessionConfigSelectOption
		if s.Options.Ungrouped != nil {
			choices = *s.Options.Ungrouped
		}
		if s.Options.Grouped != nil {
			for _, group := range *s.Options.Grouped {
				choices = append(choices, group.Options...)
			}
		}
		models := make([]agent.Model, 0, min(len(choices), 200))
		for _, choice := range choices[:min(len(choices), 200)] {
			model := agent.Model{ID: string(choice.Value), Name: line(choice.Name)}
			if choice.Description != nil {
				model.Description = line(*choice.Description)
			}
			// An id is sent back and recorded, so one of no sensible length is
			// not offered.
			if len(model.ID) <= maxModelID {
				models = append(models, model)
			}
		}
		// The one in use counts only if it is one of those offered.
		current := string(s.CurrentValue)
		if !slices.ContainsFunc(models, func(m agent.Model) bool { return m.ID == current }) {
			current = ""
		}
		c.mu.Lock()
		c.models, c.model, c.modelID = models, current, s.Id
		c.mu.Unlock()
		return
	}
}
