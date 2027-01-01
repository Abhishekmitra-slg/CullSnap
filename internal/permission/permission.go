// Package permission holds what people allow the programs that use CullSnap, and
// decides about every call. It knows no session, connection or action, so that a
// new kind of caller is a new Policy and not a new branch (design-agents.md 5.4).
package permission

import (
	"path/filepath"
	"strings"
	"time"
)

// Value is what a caller may do with a group of operations. The zero value
// denies, so that a value that was never set, or could not be read, opens nothing.
type Value string

// The values a person can set.
const (
	Deny  Value = ""
	Ask   Value = "ask"
	Allow Value = "allow"
)

// rank orders the values from closed to open. An unknown value ranks as Deny.
func (v Value) rank() int {
	switch v {
	case Ask:
		return 1
	case Allow:
		return 2
	}
	return 0
}

// atMost returns v, or limit where v is more open than limit.
func (v Value) atMost(limit Value) Value {
	if v.rank() > limit.rank() {
		v = limit
	}
	if v.rank() == 0 {
		return Deny
	}
	return v
}

// MoreOpenThan reports whether v allows more than other.
func (v Value) MoreOpenThan(other Value) bool { return v.rank() > other.rank() }

// Origin is the kind of caller.
type Origin string

// The kinds of callers.
const (
	Assistant  Origin = "assistant"  // an agent or the built-in assistant in CullSnap's window
	Connection Origin = "connection" // a program of the person's own
)

// Origins lists every kind of caller.
func Origins() []Origin { return []Origin{Assistant, Connection} }

// Group is a set of operations that the person sets together. People can read
// twelve rows; a row per tool would be read by nobody.
type Group string

// The groups.
const (
	Lists    Group = "lists"    // lists, scores, groups
	Photos   Group = "photos"   // the pictures themselves
	Faces    Group = "faces"    // faces and who is on a photo
	Analysis Group = "analysis" // local analysis and the search for similar shots
	Marks    Group = "marks"
	People   Group = "people"
	Move     Group = "move"   // move rejects or similar shots aside
	Export   Group = "export" //
	Open     Group = "open"   // change the folder that is shown
	Paid     Group = "paid"   // analysis with the person's own key
	Bring    Group = "bring"  // bring photos in
	Settings Group = "settings"
)

// Range is what a group or an action declares for one kind of caller: the value
// while the person has set nothing, and the most open value they can set.
type Range struct{ Start, Most Value }

type groupRanges struct{ assistant, connection Range }

var (
	reading = Range{Allow, Allow}
	asks    = Range{Ask, Ask}
	mayBe   = Range{Ask, Allow}
)

// limits is the table of design-external-tools.md, section 3.
var limits = map[Group]groupRanges{
	Lists:    {reading, reading},
	Photos:   {reading, reading},
	Faces:    {reading, reading},
	Analysis: {reading, reading},
	Marks:    {mayBe, mayBe},
	People:   {asks, asks},
	Move:     {asks, mayBe},
	Export:   {asks, mayBe},
	Open:     {asks, mayBe},
	Paid:     {asks, asks},
	Bring:    {asks, asks},
	Settings: {asks, asks},
}

// Groups lists every group.
func Groups() []Group {
	return []Group{Lists, Photos, Faces, Analysis, Marks, People, Move, Export, Open, Paid, Bring, Settings}
}

// Limits returns the range of a group for a kind of caller. ok is false for a
// group or an origin that does not exist.
func Limits(group Group, origin Origin) (r Range, ok bool) {
	g, ok := limits[group]
	if !ok {
		return Range{}, false
	}
	switch origin {
	case Assistant:
		return g.assistant, true
	case Connection:
		return g.connection, true
	}
	return Range{}, false
}

// onOrOff reports whether a group is only switched on or off: reading, and the
// local analysis. There is no dialog that could ask about one of its calls.
func (g Group) onOrOff() bool { return g == Lists || g == Photos || g == Faces || g == Analysis }

// proposes reports whether Ask means a proposal the person applies, and not a
// request that opens one of CullSnap's dialogs.
func (g Group) proposes() bool { return g == Marks || g == People }

// Rule is what the person has set for one caller and one group.
type Rule struct {
	Origin   Origin
	CallerID string
	Group    Group
	Value    Value

	// The bounds of a standing Allow. They count for Move, Export and Open only,
	// and such a rule without them fits nothing.
	Folder    string // Move and Open: only there and below, with links resolved
	Dest      string // Export: the one destination, with links resolved
	MaxFiles  int    // Move and Export: per call
	MaxPerDay int    // Move and Export: per day, counted in the record
	Until     time.Time
}

// Policy is what one caller may do.
type Policy struct {
	Origin   Origin
	CallerID string
	Rules    []Rule
}

// Operation is the part of an action that the gate decides by.
type Operation struct {
	Group Group
	Range Range // the action's own range for the caller's origin
}

// Subject is what one call acts on. An action of a group with bounds fills it;
// an empty field fits no rule, so that forgetting one asks the person.
type Subject struct {
	Folder string // the folder acted on, or to be opened, with links resolved
	Dest   string // the export's destination, with links resolved
	Files  int    // how many files are moved or exported
}

// Usage is what the caller has done so far, from the record.
type Usage struct {
	FilesToday int // files of this group moved or exported today
}

// Verdict is what happens with a call.
type Verdict string

// The verdicts.
const (
	Refuse  Verdict = "refuse"
	Run     Verdict = "run"
	Propose Verdict = "propose" // the person applies it
	Request Verdict = "request" // CullSnap's own dialog asks the person
)

// Decision is the answer of the gate.
type Decision struct {
	Verdict Verdict
	// Reason says why a standing Allow did not apply, or why the call is refused.
	Reason string
}

// Effective returns the value that holds for an operation: the person's rule, or
// else the start, and never more than the group and the action allow. A group
// that is only on or off takes a stored Ask as off, so that the list of tools and
// the gate agree. Faces are off while the photos are, as the person is told.
func Effective(op Operation, p Policy) (Value, *Rule) {
	if op.Group == Faces {
		photos, ok := Limits(Photos, p.Origin)
		if !ok {
			return Deny, nil
		}
		if value, rule := Effective(Operation{Group: Photos, Range: photos}, p); value == Deny {
			return Deny, rule
		}
	}
	groupRange, ok := Limits(op.Group, p.Origin)
	if !ok {
		return Deny, nil
	}
	value := op.Range.Start
	var rule *Rule
	for i := range p.Rules {
		r := &p.Rules[i]
		if r.Origin == p.Origin && r.CallerID == p.CallerID && r.Group == op.Group {
			value, rule = r.Value, r
			break
		}
	}
	value = value.atMost(op.Range.Most).atMost(groupRange.Most)
	if value == Ask && op.Group.onOrOff() {
		value = Deny
	}
	return value, rule
}

// Decide says what happens with a call. Everything it needs is in its arguments,
// and it never sees text of the caller's.
func Decide(op Operation, p Policy, subject Subject, used Usage, now time.Time) Decision {
	value, rule := Effective(op, p)
	switch value {
	case Allow:
		if reason := outside(op.Group, rule, subject, used, now); reason != "" {
			return ask(op.Group, reason)
		}
		return Decision{Verdict: Run}
	case Ask:
		return ask(op.Group, "")
	}
	return Decision{Verdict: Refuse, Reason: "this is switched off for this program"}
}

func ask(group Group, reason string) Decision {
	if group.onOrOff() {
		return Decision{Verdict: Refuse, Reason: "this is switched off for this program"}
	}
	if group.proposes() {
		return Decision{Verdict: Propose, Reason: reason}
	}
	return Decision{Verdict: Request, Reason: reason}
}

// outside says why a standing Allow does not cover a call, or "" if it does.
func outside(group Group, rule *Rule, subject Subject, used Usage, now time.Time) string {
	if rule != nil && !rule.Until.IsZero() && !now.Before(rule.Until) {
		return "the permission has ended"
	}
	bounded := group == Move || group == Export || group == Open
	if !bounded {
		return ""
	}
	if rule == nil {
		return "there is no permission for it"
	}
	if group != Export && !within(rule.Folder, subject.Folder) {
		return "the folder is not covered by the permission"
	}
	if group == Export && !same(rule.Dest, subject.Dest) {
		return "the destination is not the permitted one"
	}
	if group == Open {
		return ""
	}
	switch {
	case subject.Files <= 0 || rule.MaxFiles <= 0 || rule.MaxPerDay <= 0:
		return "the number of files is not covered by the permission"
	case subject.Files > rule.MaxFiles:
		return "more files than the permission allows at once"
	case used.FilesToday < 0 || subject.Files > rule.MaxPerDay-used.FilesToday:
		return "the day's number of files is reached"
	}
	return ""
}

// within reports whether path is root or lies below it. Both are compared as
// they are, so that a difference in case asks the person instead of guessing.
func within(root, path string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	root, path = filepath.Clean(root), filepath.Clean(path)
	// A root that ends in a separator already is the top of a drive.
	below := strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator)
	return path == root || strings.HasPrefix(path, below)
}

func same(a, b string) bool {
	return filepath.IsAbs(a) && filepath.IsAbs(b) && filepath.Clean(a) == filepath.Clean(b)
}
