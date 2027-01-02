// Package ownkey is CullSnap's own assistant: it talks to a model with the
// person's key and runs CullSnap's tools itself. It has no other tools, so it
// needs no bridge, no process and no lockdown. Every request is paid, so each
// one is held against the budget before it is sent.
package ownkey

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const (
	// stage is how the ledger names the assistant's requests.
	stage = "assistant"
	// maxRequests bounds the requests of one turn, so that a model that keeps
	// calling tools comes to an end.
	maxRequests = 50
	// maxOutput is the most a model may answer at once, thinking included.
	maxOutput = 8192
	// defaultWindow is the input a conversation is kept within when the price of
	// the model names no bound of its own.
	defaultWindow = 128_000
)

// Failure is a turn that did not work, in words for the person. The conversation
// goes on.
type Failure struct {
	Reason string
	Err    error // what happened, for the log; may be nil
}

func (f *Failure) Error() string {
	if f.Err != nil {
		return fmt.Sprintf("%s: %v", f.Reason, f.Err)
	}
	return f.Reason
}

// Unwrap returns what happened.
func (f *Failure) Unwrap() error { return f.Err }

// Config is what one conversation needs.
type Config struct {
	Chatter llm.Chatter
	Model   string
	Dialect llm.Dialect // of the connection test
	// PictureTokens is what the connection test's picture took.
	PictureTokens int64
	Price         budget.Price
	// Run counts the money of this conversation, and stops it at the amount the
	// person allowed.
	Run *budget.Run
	// Tools are CullSnap's, and Scope says what the conversation may do with them.
	Tools *actions.List
	Scope actions.Scope
}

// Runner starts CullSnap's own assistant. It serves one conversation.
type Runner struct{ config Config }

var _ agent.Runner = Runner{}

// New returns the runner of one conversation.
func New(config Config) (Runner, error) {
	switch {
	case config.Chatter == nil || config.Run == nil || config.Tools == nil || config.Scope == nil:
		return Runner{}, errors.New("ownkey: the assistant needs a model to talk to, a budget and tools")
	case config.Model == "" || config.PictureTokens <= 0:
		return Runner{}, errors.New("ownkey: the model has not been tested")
	}
	return Runner{config: config}, nil
}

// Start implements agent.Runner. Nothing is sent until the first prompt. The
// tool server of other assistants is not used.
func (r Runner) Start(_ context.Context, _ agent.Launch, _ agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	return &conversation{config: r.config, sink: sink, done: make(chan struct{})}, nil
}

type conversation struct {
	config Config
	sink   agent.Sink
	done   chan struct{}
	closed sync.Once

	mu     sync.Mutex
	busy   bool
	cancel context.CancelFunc

	// What follows belongs to the running turn.
	messages []llm.Message
	// billed is what the last request and its answer took, and counted how many
	// messages that covers. 0 when the earlier part has changed since.
	billed  int64
	counted int
	// renamed counts the calls whose id had to be replaced.
	renamed int
}

// Models implements agent.Conversation. The model is chosen in Settings.
func (c *conversation) Models() ([]agent.Model, string) {
	return []agent.Model{{ID: c.config.Model, Name: c.config.Model}}, c.config.Model
}

// SetModel implements agent.Conversation. Another model has another price and
// another agreement, so it takes a new conversation.
func (c *conversation) SetModel(context.Context, string) error {
	return &Failure{Reason: "Start a new conversation to use another model"}
}

// Done implements agent.Conversation.
func (c *conversation) Done() <-chan struct{} { return c.done }

// Err implements agent.Conversation.
func (c *conversation) Err() *agent.EndedError { return nil }

// Cancel implements agent.Conversation.
func (c *conversation) Cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
}

// Close implements agent.Conversation.
func (c *conversation) Close(context.Context) error {
	c.Cancel()
	c.closed.Do(func() { close(c.done) })
	return nil
}

// Prompt implements agent.Conversation: it sends the message, runs the tools the
// model asks for, and goes on until the model has answered.
func (c *conversation) Prompt(ctx context.Context, blocks []agent.Block) (agent.Turn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return agent.Turn{}, agent.ErrBusy
	}
	c.busy, c.cancel = true, cancel
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.busy, c.cancel = false, nil
		c.mu.Unlock()
	}()
	return c.turn(ctx, message(blocks))
}

// message joins the blocks of a prompt into one message of the person.
func message(blocks []agent.Block) llm.Message {
	m := llm.Message{Role: llm.RoleUser}
	var texts []string
	for _, b := range blocks {
		if b.Text != "" {
			texts = append(texts, b.Text)
		}
		if len(b.Image) > 0 {
			m.Pictures = append(m.Pictures, b.Image)
		}
	}
	m.Text = strings.Join(texts, "\n\n")
	return m
}

func (c *conversation) turn(ctx context.Context, prompt llm.Message) (agent.Turn, error) {
	offered, err := c.offered(ctx)
	if err != nil {
		return agent.Turn{}, err
	}
	c.messages = append(c.messages, prompt)
	usage := &agent.Usage{}
	gate := llm.NewGate(1)
	ended := func(stop agent.StopReason) (agent.Turn, error) {
		return agent.Turn{Stop: stop, Usage: usage}, nil
	}

	for request := range maxRequests {
		response, err := c.ask(ctx, gate, offered, usage)
		c.report() // also after a failure, whose request may have been billed
		var limit *budget.LimitError
		switch {
		case ctx.Err() != nil:
			return ended(agent.StopCancelled)
		case errors.As(err, &limit) && limit.Scope == budget.ScopeMonth:
			return ended(agent.StopMonthBudget)
		case errors.As(err, &limit):
			return ended(agent.StopBudget)
		case refusedAsItIs(err):
			// What was sent would be refused again, so the conversation goes back
			// to where it was last answered.
			c.rewind()
			return agent.Turn{Usage: usage}, err
		case err != nil:
			// A message that got no answer at all is not kept, so that sending it
			// again does not say it twice.
			if request == 0 {
				c.messages, c.billed = c.messages[:len(c.messages)-1], 0
			}
			return agent.Turn{Usage: usage}, err
		}
		if response.Text != "" {
			c.sink.Text(response.Text)
		}
		calls, extra := response.Calls, response.Extra
		// An id that the conversation has already, as one that CullSnap gave after
		// shortening can be, would join the wrong call and result.
		for i := range calls {
			if c.hasCall(calls[i].ID) {
				c.renamed++
				calls[i].ID, extra = fmt.Sprintf("call_again_%d", c.renamed), nil
			}
		}
		// The calls of an answer that was cut off or refused are never run, and
		// what came sealed with them can't go back without them.
		if response.Finish != llm.FinishTools && len(calls) > 0 {
			calls, extra = nil, nil
		}
		if response.Text != "" || len(calls) > 0 {
			c.messages = append(c.messages, llm.Message{
				Role: llm.RoleAssistant, Text: response.Text, Calls: calls, Extra: extra,
			})
			if response.Usage.Known {
				c.counted = len(c.messages)
			}
		}
		switch response.Finish {
		case llm.FinishTools:
			c.run(ctx, offered, calls)
			if ctx.Err() != nil {
				return ended(agent.StopCancelled)
			}
		case llm.FinishLength:
			return ended(agent.StopMaxTokens)
		case llm.FinishRefused:
			return ended(agent.StopRefusal)
		default:
			return ended(agent.StopEndTurn)
		}
	}
	return ended(agent.StopMaxTurns)
}

// refusedAsItIs says that the provider would refuse the same conversation again.
func refusedAsItIs(err error) bool {
	var failed *llm.Error
	return errors.As(err, &failed) && (failed.Kind == llm.BadRequest || failed.Kind == llm.TooLarge)
}

// rewind drops everything after the last answer that asked for nothing.
func (c *conversation) rewind() {
	end := len(c.messages)
	for end > 0 && (c.messages[end-1].Role != llm.RoleAssistant || len(c.messages[end-1].Calls) > 0) {
		end--
	}
	c.messages, c.billed, c.counted = c.messages[:end], 0, 0
}

func (c *conversation) hasCall(id string) bool {
	return slices.ContainsFunc(c.messages, func(m llm.Message) bool {
		return slices.ContainsFunc(m.Calls, func(call llm.ToolCall) bool { return call.ID == id })
	})
}

// report says what the conversation has cost so far.
func (c *conversation) report() {
	if !c.config.Price.Known {
		return
	}
	cost := float64(c.config.Run.Spent().Cost) / float64(budget.USD)
	c.sink.Context(agent.ContextUsage{Used: c.billed, Size: c.window(), Cost: &cost, CostCurrency: "USD"})
}

// run runs the calls of one answer, one after another, and adds a result for
// each: the conversation can't go on without them, also after a stop.
func (c *conversation) run(ctx context.Context, offered []llm.ToolSpec, calls []llm.ToolCall) {
	for _, call := range calls {
		result := llm.Message{Role: llm.RoleTool, CallID: call.ID}
		switch {
		case ctx.Err() != nil:
			result.Text = "The person stopped this."
		case call.Refused != "":
			result.Text = call.Refused
		case !slices.ContainsFunc(offered, func(t llm.ToolSpec) bool { return t.Name == call.Name }):
			result.Text = "There is no such tool."
		default:
			callCtx, done := context.WithTimeout(ctx, callLimit)
			reply, err := c.config.Tools.Invoke(callCtx, c.config.Scope, call.Name, call.Arguments)
			done()
			if err != nil {
				result.Text = err.Error()
				break
			}
			result.Text = string(reply.JSON)
			for _, image := range reply.Images {
				result.Pictures = append(result.Pictures, image.Data)
			}
		}
		c.messages = append(c.messages, result)
	}
}

// offered are the tools that the person's rules allow now. The gate decides
// again at every call.
func (c *conversation) offered(ctx context.Context) ([]llm.ToolSpec, error) {
	rules, err := c.config.Scope.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("ownkey: failed to read the permissions: %w", err)
	}
	caller := c.config.Scope.Caller()
	origin := caller.Kind.Origin()
	var tools []llm.ToolSpec
	for _, a := range c.config.Tools.Offered(policy(caller, rules)) {
		schema, err := json.Marshal(a.InputFor(origin))
		if err != nil {
			return nil, fmt.Errorf("ownkey: failed to describe %s: %w", a.ID(), err)
		}
		tools = append(tools, llm.ToolSpec{Name: a.ToolName(), Description: a.Spec().Description, Schema: schema})
	}
	return tools, nil
}
