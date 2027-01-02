// Package agent runs the assistants that look at photos for the person: programs
// that speak the Agent Client Protocol, and later CullSnap's own.
//
// This file is what the rest of CullSnap sees of them. internal/agent/acp is the
// first Runner and the only code that knows the protocol.
package agent

import (
	"context"
	"cullsnap/internal/agent/toolserver"
	"errors"
	"fmt"
)

// Runner starts one kind of agent. The ACP runner is the first; one that loops a
// model with the person's own key fits as well.
type Runner interface {
	// Start starts a conversation that is ready for its first prompt. It returns
	// a *SignInError when the person has to sign in first.
	Start(ctx context.Context, launch Launch, tools Tools, sink Sink) (Conversation, error)
}

// Tools is how an agent is given CullSnap's tools.
type Tools struct {
	Server toolserver.ServerSpec
	// Asked is closed once the agent has asked for the list of tools.
	Asked <-chan struct{}
}

// Conversation is one running agent.
type Conversation interface {
	// Prompt runs one turn. Only one runs at a time. After an *EndedError the
	// conversation is over, and so it is after a *SignInError, which some agents
	// give only now.
	Prompt(ctx context.Context, blocks []Block) (Turn, error)
	// Cancel asks the running turn to stop.
	Cancel()
	// Models lists the models the agent offers and the one in use. It is empty
	// for an agent that offers no choice.
	Models() (models []Model, current string)
	// SetModel chooses a model for the next turns.
	SetModel(ctx context.Context, id string) error
	// Done is closed when the conversation is over.
	Done() <-chan struct{}
	// Err says why the conversation is over, or nil while it runs.
	Err() *EndedError
	// Close ends the program and all it started. It can be called again.
	Close(ctx context.Context) error
}

// Block is one part of a prompt: text, or a picture.
type Block struct {
	Text     string
	Image    []byte
	MIMEType string
}

// StopReason says why a turn ended.
type StopReason string

// The reasons.
const (
	StopEndTurn   StopReason = "end_turn"
	StopMaxTokens StopReason = "max_tokens"
	StopMaxTurns  StopReason = "max_turn_requests"
	StopRefusal   StopReason = "refusal"
	StopCancelled StopReason = "cancelled"
	// StopTurnLimit is CullSnap's own: the turn took too long. Unlike a stop by
	// the person, the window offers to go on.
	StopTurnLimit StopReason = "turn_limit"
	// StopBudget is CullSnap's own assistant at the amount the person allowed for
	// the conversation, and StopMonthBudget at the provider's budget for the
	// month.
	StopBudget      StopReason = "budget"
	StopMonthBudget StopReason = "month_budget"
)

// Turn is how a turn ended.
type Turn struct {
	Stop StopReason
	// Usage is nil when the agent does not report its use. That is not zero.
	Usage *Usage
}

// Usage is the tokens of one turn.
type Usage struct {
	Input, Output, Total int64
}

// ContextUsage is how full the conversation is, and what it has cost if the
// agent says so.
type ContextUsage struct {
	Used, Size   int64
	Cost         *float64 // nil when not reported
	CostCurrency string
}

// ToolCall is a tool that the agent says it uses. Every text in it is the
// agent's and untrusted.
type ToolCall struct {
	ID     string
	Title  string
	Kind   string
	Status string // pending, in_progress, completed or failed
	// Ours reports that the call is one of CullSnap's tools.
	Ours bool
}

// PlanEntry is one line of the agent's plan.
type PlanEntry struct {
	Content, Priority, Status string
}

// Model is one the agent offers.
type Model struct {
	ID, Name, Description string
}

// Sink takes what the agent says. Its calls must return at once, and every text
// it gets is untrusted.
type Sink interface {
	Text(chunk string)
	Thought(chunk string)
	ToolCall(call ToolCall)
	Plan(entries []PlanEntry)
	Context(usage ContextUsage)
	// Refused says that the agent wanted to do something CullSnap does not allow.
	Refused(title string)
}

// AuthMethod is a way to sign in that the agent offers and CullSnap allows.
type AuthMethod struct {
	ID, Name, Description string
}

// SignInError says that the person has to sign in before a conversation starts.
type SignInError struct {
	// Methods are the ways the agent offers that CullSnap allows. It is empty
	// for an agent whose sign-in happens in a terminal.
	Methods []AuthMethod
}

func (e *SignInError) Error() string { return "the agent needs you to sign in" }

// EndedError says that a conversation is over and why, in words for the person.
type EndedError struct {
	Reason string
	Err    error // what happened, for the log; may be nil
}

func (e *EndedError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Reason, e.Err)
	}
	return e.Reason
}

func (e *EndedError) Unwrap() error { return e.Err }

// ErrBusy refuses a prompt while a turn runs.
var ErrBusy = errors.New("the assistant is still working")
