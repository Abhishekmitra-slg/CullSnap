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

const (
	// maxName bounds a tool's name, and maxReason what is said about wrong
	// arguments, in the log and in errors.
	maxName   = 64
	maxReason = 300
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
	// Place returns the folder the caller works on together with the ids that
	// belong to it, in one answer: the person may open another folder at any time,
	// and old ids must not meet the new one.
	Place(ctx context.Context) Place
	// Usage returns what the caller has moved or exported today.
	Usage(ctx context.Context, group permission.Group) (permission.Usage, error)
}

// Place is where a caller works.
type Place struct {
	Folder string // empty while the caller has no folder
	IDs    *IDs   // never nil
}

// Watcher is a Scope that is told about each call, to count it, record it and
// show it.
type Watcher interface {
	// Began is told the action before it runs. It refuses it with an *Error, for
	// instance at a limit. folder is the one the call works on, "" for an action
	// that needs none: the window may show another one by now. The handler runs with the context it returns, which
	// ties the call to the caller's turn, and done is told once how it ended.
	Began(ctx context.Context, action Spec, folder string) (context.Context, func(Ended), error)
}

// Named is a Scope whose caller is given the names and paths of files, and may
// name a photo by them. Only a program of the person's own can be one.
type Named interface {
	Names() bool
}

// Bounded is a Scope that may see only some folders. A list of folders gives the
// path of those alone: a folder's name often says whose photos it holds.
type Bounded interface {
	Permitted(ctx context.Context, folder string) bool
}

// Ended is how a call ended.
type Ended struct {
	Verdict  permission.Verdict // empty when it ended before the gate was asked
	Pictures int                // pictures in the answer
	Failed   bool
}

// Call is one call of an action, as its handler sees it.
type Call struct {
	Scope    Scope
	Caller   Caller
	Folder   string // empty only for an action that needs none
	IDs      *IDs
	Decision permission.Decision // Run, Propose or Request; a refused call has no handler run
	Names    bool                // answers and parameters may hold paths

	policy permission.Policy
}

// Allows reports whether the person has left a group open to this caller. A
// handler asks it before it adds to its answer what belongs to another group
// than its own, such as who is on a photo.
func (c *Call) Allows(group permission.Group) bool {
	limit, ok := permission.Limits(group, c.policy.Origin)
	if !ok {
		return false
	}
	value, _ := permission.Effective(permission.Operation{Group: group, Range: limit}, c.policy)
	return value != permission.Deny
}

// path returns path if the caller is given the names of files, and else nothing.
func (c *Call) path(path string) string {
	if c.Names {
		return path
	}
	return ""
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
	// The name is the caller's text until it was found, so only its start is kept.
	name := truncate(tool, maxName)
	err := safely.Do("tool "+name, func() (err error) {
		a, ok := l.Tool(tool)
		if !ok || !a.Ready() {
			return Errorf(CodeRefused, "there is no such tool")
		}
		if err := scope.Check(ctx); err != nil {
			return err
		}
		place, raw, err := placeOf(ctx, scope, a, raw)
		if err != nil {
			return err
		}
		c := &Call{Scope: scope, Caller: caller, IDs: place.IDs}
		if named, ok := scope.(Named); ok {
			c.Names = caller.Kind == Outside && named.Names()
		}
		if a.spec.Folder != NoFolder {
			if place.Folder == "" {
				return Errorf(CodeFolderNeeded, "a folder has to be opened in CullSnap first")
			}
			c.Folder = place.Folder
		}
		if watcher, ok := scope.(Watcher); ok {
			bound, done, err := watcher.Began(ctx, a.Spec(), c.Folder)
			if err != nil {
				return err
			}
			// Also told about a handler that panics.
			ended := Ended{Failed: true}
			defer func() { done(ended) }()
			defer func() { ended.Verdict = c.Decision.Verdict }()
			reply, err = a.run(bound, c, a.Operation(caller.Kind.Origin()), raw)
			ended.Pictures, ended.Failed = len(reply.Images), err != nil
			verdict = c.Decision.Verdict
			return err
		}
		reply, err = a.run(ctx, c, a.Operation(caller.Kind.Origin()), raw)
		verdict = c.Decision.Verdict
		return err
	})
	// Parameters and results are not logged: they hold the person's words.
	logger.Log.Debug("tool call", slog.String("tool", name), slog.String("caller", caller.ID),
		slog.String("verdict", string(verdict)), slog.Bool("failed", err != nil))
	if err == nil {
		return reply, nil
	}
	var public *Error
	if errors.As(err, &public) {
		return Reply{}, public
	}
	logger.Log.Warn("tool call failed", slog.String("tool", name), slog.Any("error", err))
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
//
// The value is made from what was checked and not from raw: of a key given twice
// the check sees the last one only, while decoding into a struct would merge both.
func decode[P any](input validator, raw []byte) (params P, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	var instance map[string]any
	if err := json.Unmarshal(raw, &instance); err != nil || instance == nil {
		return params, Errorf(CodeInvalid, "the arguments must be a JSON object")
	}
	if err := input.Validate(instance); err != nil {
		return params, wrongArguments(err)
	}
	checked, err := json.Marshal(instance)
	if err != nil {
		return params, wrongArguments(err)
	}
	if err := json.Unmarshal(checked, &params); err != nil {
		return params, wrongArguments(err)
	}
	return params, nil
}

// wrongArguments says what is wrong, cut short: the text can repeat what was sent.
func wrongArguments(err error) *Error {
	return Errorf(CodeInvalid, "wrong arguments: %s", truncate(err.Error(), maxReason))
}

// decide asks the gate and puts its answer in the call.
func (c *Call) decide(ctx context.Context, op permission.Operation, params any) error {
	rules, err := c.Scope.Rules(ctx)
	if err != nil {
		return fmt.Errorf("failed to read the permissions: %w", err)
	}
	policy := permission.Policy{Origin: c.Caller.Kind.Origin(), CallerID: c.Caller.ID, Rules: rules}
	c.policy = policy
	// Before anything is measured, which may read the disk.
	if value, _ := permission.Effective(op, policy); value == permission.Deny {
		c.Decision = permission.Decision{Verdict: permission.Refuse}
		return switchedOff()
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
	c.Decision = permission.Decide(op, policy, subject, used, time.Now())
	if c.Decision.Verdict == permission.Refuse {
		return switchedOff()
	}
	return nil
}

func switchedOff() *Error {
	return Errorf(CodeRefused, "this is switched off for this program. The person can change it in CullSnap's Settings. Do not try again")
}
