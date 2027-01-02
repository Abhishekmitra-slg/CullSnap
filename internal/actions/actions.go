// Package actions is the one list of what can be done with CullSnap. Agents and
// the person's own programs get their tools from it, and a test fails when a
// method of the window has no entry, so that a new feature can't be forgotten.
//
// Every call goes through List.Invoke: the caller's owner is asked, the
// parameters are checked against their schema, the gate of internal/permission
// decides, and only then does the handler run. Nothing here may assume that
// CullSnap started the caller (design-agents.md 5.4).
package actions

import (
	"context"
	"cullsnap/internal/permission"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Effect says what an action does to the person's things.
type Effect string

// The effects.
const (
	Read    Effect = "read"
	View    Effect = "view"    // changes what the window shows, nothing else
	Mark    Effect = "mark"    // flags, stars, which similar shot stays, people's names
	Move    Effect = "move"    // files change their folder
	Export  Effect = "export"  // files are written somewhere
	Analyze Effect = "analyze" // local computing time
	Spend   Effect = "spend"   // money or data to a provider
	Bring   Effect = "bring"   // files come in: import, cloud download, trimmed copy
	Setting Effect = "setting" // one setting of a fixed list
	Install Effect = "install" // models, assistants
	Guard   Effect = "guard"   // keys, budgets, limits, consent, updates, deleting data: never open
)

// effectGroups says which groups an effect may be in. It keeps an action from
// being filed in a group that is more open than what the action does.
var effectGroups = map[Effect][]permission.Group{
	Read:    {permission.Lists, permission.Photos, permission.Faces},
	View:    {permission.Lists, permission.Settings},
	Mark:    {permission.Marks, permission.People},
	Move:    {permission.Move},
	Export:  {permission.Export},
	Analyze: {permission.Analysis},
	Spend:   {permission.Paid},
	Bring:   {permission.Bring, permission.Open},
	Setting: {permission.Settings},
	Install: {permission.Settings},
}

// startsAsking reports whether the person has to be asked about an effect until
// they say otherwise, because it changes something that lasts.
func (e Effect) startsAsking() bool {
	switch e {
	case Mark, Move, Export, Spend, Bring, Setting, Install:
		return true
	}
	return false
}

// Folder says whether an action needs a folder of photos.
type Folder string

// The folder needs.
const (
	NoFolder    Folder = "none"
	AnyFolder   Folder = "any"   // the caller's folder, shown or not
	ShownFolder Folder = "shown" // only the folder the window shows
)

// Undo says how what an action did is taken back.
type Undo string

// The ways back.
const (
	UndoNone    Undo = "none"
	UndoHistory Undo = "history" // the window's undo
	UndoMove    Undo = "move"    // the files are put back
)

// ToolsVersion counts the changes that can break a program of the person's own:
// a tool, a parameter or a field of an answer that is gone or has another type,
// or a parameter that is newly required. Their scripts depend on these names, so
// CI fails such a change unless this number goes up (internal/actiongen).
const ToolsVersion = 1

// Exposure says who may use an action. The zero value is closed. It can only be
// opened by Open, which takes both kinds of caller, so that neither is forgotten.
type Exposure struct {
	open                  bool
	assistant, connection permission.Range
}

// AssistantRange is what an action declares for assistants.
type AssistantRange struct{ r permission.Range }

// ConnectionRange is what an action declares for the person's own programs.
type ConnectionRange struct{ r permission.Range }

// ForAssistants declares the start and the most open value for assistants.
func ForAssistants(start, most permission.Value) AssistantRange {
	return AssistantRange{permission.Range{Start: start, Most: most}}
}

// ForConnections declares the start and the most open value for connections.
func ForConnections(start, most permission.Value) ConnectionRange {
	return ConnectionRange{permission.Range{Start: start, Most: most}}
}

// Open offers an action to both kinds of caller, within the ranges.
func Open(assistant AssistantRange, connection ConnectionRange) Exposure {
	return Exposure{open: true, assistant: assistant.r, connection: connection.r}
}

// Spec describes an action that a caller may use.
type Spec struct {
	ID          string // "marks.set"; as a tool "marks_set"
	Title       string // for the record: "Suggest marks"
	Description string // for the caller
	Effect      Effect
	Group       permission.Group
	Folder      Folder
	Undo        Undo
	Methods     []string // the methods of the window that do the same
	// Main is the parameter that a command takes as plain arguments, such as the
	// ids of photos. Empty where every parameter is a flag.
	Main string
	// Pictures is how many pictures one call answers with at most, which the
	// limits on pictures reserve before it runs.
	Pictures int
	Exposure Exposure
}

// Action is one thing that can be done with CullSnap.
type Action struct {
	spec    Spec
	why     string // why a closed action is closed
	in, out *jsonschema.Schema
	result  reflect.Type // of what the handler answers
	input   *jsonschema.Resolved
	run     runner
	err     error // why Define could not make it; NewList reports it
}

type runner func(ctx context.Context, c *Call, op permission.Operation, raw []byte) (Reply, error)

// Closed is an action that no caller ever gets. It is in the list to be counted:
// why says what keeps it closed.
func Closed(id, why string, methods ...string) Action {
	return Action{spec: Spec{ID: id, Methods: methods}, why: why}
}

// Planned declares an action whose handler comes with a later change. Its
// ranges are checked like any other's, and no caller is offered it.
func Planned(spec Spec) Action { return Action{spec: spec} }

// Define ties a handler with typed parameters to its schemas. P must be a
// struct; R is what the caller gets as JSON.
func Define[P, R any](spec Spec, handler func(ctx context.Context, c *Call, params P) (R, error)) Action {
	a := Action{spec: spec}
	in, err := jsonschema.For[P](nil)
	if err != nil {
		a.err = fmt.Errorf("failed to make the parameters' schema of %s: %w", spec.ID, err)
		return a
	}
	out, err := jsonschema.For[R](nil)
	if err != nil {
		a.err = fmt.Errorf("failed to make the result's schema of %s: %w", spec.ID, err)
		return a
	}
	if in.Type != "object" || out.Type != "object" {
		a.err = fmt.Errorf("%s: parameters and result must be structs", spec.ID)
		return a
	}
	resolved, err := in.Resolve(nil)
	if err != nil {
		a.err = fmt.Errorf("failed to resolve the parameters' schema of %s: %w", spec.ID, err)
		return a
	}
	a.in, a.out, a.input = in, out, resolved
	a.result = reflect.TypeFor[R]()
	a.run = typedRunner(a.spec.ID, resolved, handler)
	return a
}

// ID is the action's id, such as "marks.set".
func (a *Action) ID() string { return a.spec.ID }

// ToolName is the name the action has as a tool, such as "marks_set".
func (a *Action) ToolName() string { return strings.ReplaceAll(a.spec.ID, ".", "_") }

// Spec returns what was declared. A closed action has only ID and Methods.
func (a *Action) Spec() Spec {
	s := a.spec
	s.Methods = slices.Clone(s.Methods)
	return s
}

// Why says what keeps a closed action closed.
func (a *Action) Why() string { return a.why }

// IsOpen reports whether some caller may be allowed to use the action.
func (a *Action) IsOpen() bool { return a.spec.Exposure.open }

// Ready reports whether the action is open and has its handler.
func (a *Action) Ready() bool { return a.IsOpen() && a.run != nil }

// Hints say how careful a program's own dialogs should be with a tool. They are
// advice to the program; the gate of internal/permission is what holds.
type Hints struct {
	ReadOnly    bool `json:"read_only"`
	Destructive bool `json:"destructive"`
	Idempotent  bool `json:"idempotent"`
	OpenWorld   bool `json:"open_world"` // reaches beyond this computer
}

// Hints are made from the action's effect, so that no tool declares its own.
func (a *Action) Hints() Hints {
	return Hints{
		ReadOnly:    a.spec.Effect == Read,
		Destructive: a.spec.Effect == Move,
		Idempotent:  a.spec.Effect == Mark,
		OpenWorld:   a.spec.Effect == Spend,
	}
}

// Schemas returns the schemas of parameters and result. Both are nil for an
// action without a handler. The caller must not change them.
func (a *Action) Schemas() (in, out *jsonschema.Schema) { return a.in, a.out }

// ResultType is the type of what the handler answers, and nil without one.
func (a *Action) ResultType() reflect.Type { return a.result }

// Operation returns what the gate decides by for a kind of caller.
func (a *Action) Operation(origin permission.Origin) permission.Operation {
	op := permission.Operation{Group: a.spec.Group}
	switch origin {
	case permission.Assistant:
		op.Range = a.spec.Exposure.assistant
	case permission.Connection:
		op.Range = a.spec.Exposure.connection
	}
	return op
}

var idPattern = regexp.MustCompile(`^[a-z]+(_[a-z]+)*(\.[a-z]+(_[a-z]+)*)+$`)

// check says everything that is wrong with one action.
func (a *Action) check() error {
	if a.err != nil {
		return a.err
	}
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(a.spec.ID+": "+format, args...))
	}
	if !idPattern.MatchString(a.spec.ID) {
		fail("an id is words in lower case with dots between them")
	}
	if !a.spec.Exposure.open {
		switch {
		case a.why == "":
			fail("a closed action says why, and an open one is made with Open")
		case a.run != nil:
			fail("a closed action has no handler")
		}
		return errors.Join(errs...)
	}
	s := a.spec
	if s.Title == "" || s.Description == "" {
		fail("title and description are needed")
	}
	if !slices.Contains(effectGroups[s.Effect], s.Group) {
		fail("an action with effect %q can't be in group %q", s.Effect, s.Group)
	}
	if !slices.Contains([]Folder{NoFolder, AnyFolder, ShownFolder}, s.Folder) {
		fail("unknown folder need %q", s.Folder)
	}
	if !slices.Contains([]Undo{UndoNone, UndoHistory, UndoMove}, s.Undo) {
		fail("unknown way back %q", s.Undo)
	}
	if s.Main != "" && a.in != nil && a.in.Properties[s.Main] == nil {
		fail("its main parameter %q is not one of its parameters", s.Main)
	}
	for _, origin := range permission.Origins() {
		r := a.Operation(origin).Range
		limit, _ := permission.Limits(s.Group, origin)
		switch {
		case r.Start.MoreOpenThan(r.Most):
			fail("%s starts more open than its most", origin)
		case r.Most.MoreOpenThan(limit.Most):
			fail("%s may be set more open than the group %q allows", origin, s.Group)
		case r.Start.MoreOpenThan(limit.Start):
			fail("%s starts more open than the group %q does", origin, s.Group)
		case s.Effect.startsAsking() && r.Start == permission.Allow:
			fail("%s must be asked about an effect %q at first", origin, s.Effect)
		}
	}
	return errors.Join(errs...)
}

// List is the checked list of actions. It does not change once made.
type List struct {
	actions []Action
	byTool  map[string]int
}

// NewList checks the actions and puts them together.
func NewList(all ...Action) (*List, error) {
	l := &List{actions: all, byTool: make(map[string]int, len(all))}
	methods := map[string]string{}
	var errs []error
	for i := range l.actions {
		a := &l.actions[i]
		if err := a.check(); err != nil {
			errs = append(errs, err)
		}
		if _, known := l.byTool[a.ToolName()]; known {
			errs = append(errs, fmt.Errorf("%s: a second action has this name", a.ID()))
		}
		l.byTool[a.ToolName()] = i
		for _, method := range a.spec.Methods {
			if other, known := methods[method]; known {
				errs = append(errs, fmt.Errorf("%s: method %s is in %s already", a.ID(), method, other))
			}
			methods[method] = a.ID()
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("the list of actions is wrong: %w", err)
	}
	return l, nil
}

// All returns every action in the order of the list. The caller must not change them.
func (l *List) All() []*Action {
	all := make([]*Action, len(l.actions))
	for i := range l.actions {
		all[i] = &l.actions[i]
	}
	return all
}

// Tool returns the action with a tool name.
func (l *List) Tool(name string) (*Action, bool) {
	i, ok := l.byTool[name]
	if !ok {
		return nil, false
	}
	return &l.actions[i], true
}

// Offered returns the actions that a caller with this policy is told about: the
// ones that have a handler and are not switched off for it.
func (l *List) Offered(policy permission.Policy) []*Action {
	var offered []*Action
	for i := range l.actions {
		a := &l.actions[i]
		if !a.Ready() {
			continue
		}
		if value, _ := permission.Effective(a.Operation(policy.Origin), policy); value != permission.Deny {
			offered = append(offered, a)
		}
	}
	return offered
}
