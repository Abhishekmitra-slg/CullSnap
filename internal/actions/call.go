package actions

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"cullsnap/internal/safely"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Kind is what sort of caller is asking.
type Kind string

// The kinds.
const (
	Session Kind = "session" // an agent that CullSnap started
	Builtin Kind = "builtin" // CullSnap's own assistant
	Outside Kind = "outside" // a program of the person's own
)

// Origin returns the column of the permission table for a kind. A kind that is
// not known gets no column, and so nothing.
func (k Kind) Origin() permission.Origin {
	switch k {
	case Session, Builtin:
		return permission.Assistant
	case Outside:
		return permission.Connection
	}
	return ""
}

// Caller says who asks. It is set by whoever accepted the connection, never by
// the caller itself.
type Caller struct {
	ID   string
	Kind Kind
	Name string // for the record and the cards
}

// Scope is what belongs to one caller. A session is the first implementation,
// and a connection the second. Its methods are called from several goroutines.
type Scope interface {
	Caller() Caller
	// Check refuses a call that may not be made now: the caller's time is over,
	// consent is missing, or a limit is reached. It returns an *Error to say why.
	Check(ctx context.Context) error
	// Rules returns what the person has set for this caller, as it is now.
	Rules(ctx context.Context) ([]permission.Rule, error)
	// Folder returns the folder the caller works on. ok is false without one.
	Folder(ctx context.Context) (folder string, ok bool)
	// IDs returns the names this caller has for photos, people and groups.
	IDs() *IDs
	// Usage returns what the caller has moved or exported today.
	Usage(ctx context.Context, group permission.Group) (permission.Usage, error)
}

// Call is one call of an action, as its handler sees it.
type Call struct {
	Scope    Scope
	Caller   Caller
	Folder   string // empty only for an action that needs none
	IDs      *IDs
	Decision permission.Decision // Run, Propose or Request; a refused call has no handler run
}

// Measured is what the parameters of a move, an export or a folder change
// implement, so that the gate can hold them to the bounds of a standing
// permission. Without it every such call asks the person.
type Measured interface {
	Measure(ctx context.Context, c *Call) (permission.Subject, error)
}

// Invoke runs one call: it asks the scope, checks the parameters, asks the gate
// and runs the handler. Every error it returns is an *Error, fit to give to the
// caller; what else went wrong is in the log.
func (l *List) Invoke(ctx context.Context, scope Scope, tool string, raw []byte) (Reply, error) {
	caller := scope.Caller()
	var reply Reply
	var verdict permission.Verdict
	err := safely.Do("tool "+tool, func() (err error) {
		a, ok := l.Tool(tool)
		if !ok || !a.Ready() {
			return Errorf(CodeRefused, "there is no such tool")
		}
		if err := scope.Check(ctx); err != nil {
			return err
		}
		c := &Call{Scope: scope, Caller: caller, IDs: scope.IDs()}
		if a.spec.Folder != NoFolder {
			folder, open := scope.Folder(ctx)
			if !open {
				return Errorf(CodeFolderNeeded, "a folder has to be opened in CullSnap first")
			}
			c.Folder = folder
		}
		reply, err = a.run(ctx, c, a.Operation(caller.Kind.Origin()), raw)
		verdict = c.Decision.Verdict
		return err
	})
	// Parameters and results are not logged: they hold the person's words.
	logger.Log.Debug("tool call", slog.String("tool", tool), slog.String("caller", caller.ID),
		slog.String("verdict", string(verdict)), slog.Bool("failed", err != nil))
	if err == nil {
		return reply, nil
	}
	var public *Error
	if errors.As(err, &public) {
		return Reply{}, public
	}
	logger.Log.Warn("tool call failed", slog.String("tool", tool), slog.Any("error", err))
	return Reply{}, Errorf(CodeFailed, "CullSnap could not do this")
}

// typedRunner is the part of a call that needs the parameters' type.
func typedRunner[P, R any](id string, input validator, handler func(context.Context, *Call, P) (R, error)) runner {
	return func(ctx context.Context, c *Call, op permission.Operation, raw []byte) (Reply, error) {
		params, err := decode[P](input, raw)
		if err != nil {
			return Reply{}, err
		}
		if err := c.decide(ctx, op, params); err != nil {
			return Reply{}, err
		}
		result, err := handler(ctx, c, params)
		if err != nil {
			return Reply{}, fmt.Errorf("%s: %w", id, err)
		}
		return encode(result)
	}
}

type validator interface{ Validate(instance any) error }

// decode checks the parameters against the schema before they become a value:
// an unknown field, or one in other letters, is refused.
func decode[P any](input validator, raw []byte) (params P, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	var instance map[string]any
	if err := json.Unmarshal(raw, &instance); err != nil || instance == nil {
		return params, Errorf(CodeInvalid, "the arguments must be a JSON object")
	}
	if err := input.Validate(instance); err != nil {
		return params, Errorf(CodeInvalid, "wrong arguments: %v", err)
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return params, Errorf(CodeInvalid, "wrong arguments: %v", err)
	}
	return params, nil
}

// decide asks the gate and puts its answer in the call.
func (c *Call) decide(ctx context.Context, op permission.Operation, params any) error {
	rules, err := c.Scope.Rules(ctx)
	if err != nil {
		return fmt.Errorf("failed to read the permissions: %w", err)
	}
	var subject permission.Subject
	if measured, ok := params.(Measured); ok {
		if subject, err = measured.Measure(ctx, c); err != nil {
			return err
		}
	}
	used, err := c.Scope.Usage(ctx, op.Group)
	if err != nil {
		return fmt.Errorf("failed to read what was done today: %w", err)
	}
	policy := permission.Policy{Origin: c.Caller.Kind.Origin(), CallerID: c.Caller.ID, Rules: rules}
	c.Decision = permission.Decide(op, policy, subject, used, time.Now())
	if c.Decision.Verdict == permission.Refuse {
		return Errorf(CodeRefused, "%s. It waits for the person in CullSnap, who can change it in Settings", c.Decision.Reason)
	}
	return nil
}
