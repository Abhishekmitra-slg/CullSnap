package permission

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func root(parts ...string) string {
	base := "/"
	if runtime.GOOS == "windows" {
		base = `C:\`
	}
	return filepath.Join(append([]string{base}, parts...)...)
}

// The table of design-external-tools.md, section 3. Opening something means
// changing it here as well, where a reviewer sees it.
func TestLimits(t *testing.T) {
	a, k, w := Range{Allow, Allow}, Range{Ask, Ask}, Range{Ask, Allow}
	want := map[Group][2]Range{ // assistant, connection
		Lists: {a, a}, Photos: {a, a}, Faces: {a, a}, Analysis: {a, a},
		Marks: {w, w}, People: {k, k},
		Move: {k, w}, Export: {k, w}, Open: {k, w},
		Paid: {k, k}, Bring: {k, k}, Settings: {k, k},
	}
	require.Len(t, Groups(), len(want))
	for _, group := range Groups() {
		for i, origin := range []Origin{Assistant, Connection} {
			got, ok := Limits(group, origin)
			require.True(t, ok, group)
			assert.Equal(t, want[group][i], got, "%s for %s", group, origin)
		}
	}
	_, ok := Limits("admin", Assistant)
	assert.False(t, ok)
	_, ok = Limits(Lists, "stranger")
	assert.False(t, ok)
}

// Every group against every origin and every set value: nothing gets more than
// the table says, whatever is stored.
func TestDecideNeverMoreThanTheTable(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	open := Range{Allow, Allow}
	for _, group := range Groups() {
		for _, origin := range Origins() {
			limit, _ := Limits(group, origin)
			for _, value := range []Value{Deny, Ask, Allow, "everything"} {
				p := Policy{Origin: origin, CallerID: "x", Rules: []Rule{{
					Origin: origin, CallerID: "x", Group: group, Value: value,
					Folder: root("p"), Dest: root("out"), MaxFiles: 10, MaxPerDay: 10,
				}}}
				got := Decide(Operation{group, open}, p, Subject{Folder: root("p"), Dest: root("out"), Files: 1}, Usage{}, now)
				name := string(group) + " " + string(origin) + " " + string(value)
				switch {
				case value == Deny || value == "everything":
					assert.Equal(t, Refuse, got.Verdict, name)
				case value == Allow && limit.Most == Allow:
					assert.Equal(t, Run, got.Verdict, name)
				case group == Lists || group == Photos || group == Faces || group == Analysis:
					assert.Equal(t, Refuse, got.Verdict, name)
				case group == Marks || group == People:
					assert.Equal(t, Propose, got.Verdict, name)
				default:
					assert.Equal(t, Request, got.Verdict, name)
				}
			}
		}
	}
}

func TestDecideBounds(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	base := Rule{
		Origin: Connection, CallerID: "c1", Group: Move, Value: Allow,
		Folder: root("photos", "2026"), MaxFiles: 200, MaxPerDay: 1000,
	}
	exportRule := base
	exportRule.Group, exportRule.Dest, exportRule.Folder = Export, root("out"), ""
	openRule := Rule{Origin: Connection, CallerID: "c1", Group: Open, Value: Allow, Folder: root("photos")}
	in := Subject{Folder: root("photos", "2026", "wedding"), Files: 200}

	tests := []struct {
		name    string
		rule    Rule
		change  func(*Rule)
		subject Subject
		used    int
		want    Verdict
	}{
		{name: "inside", rule: base, subject: in, want: Run},
		{name: "the folder itself", rule: base, subject: Subject{Folder: root("photos", "2026"), Files: 1}, want: Run},
		{name: "beside it", rule: base, subject: Subject{Folder: root("photos", "2026x"), Files: 1}, want: Request},
		{name: "above it", rule: base, subject: Subject{Folder: root("photos"), Files: 1}, want: Request},
		{name: "out through dots", rule: base, subject: Subject{Folder: root("photos", "2026") + "/../2025", Files: 1}, want: Request},
		{name: "a name that starts with dots", rule: base, subject: Subject{Folder: root("photos", "2026", "..more"), Files: 1}, want: Run},
		{name: "relative", rule: base, subject: Subject{Folder: "photos/2026", Files: 1}, want: Request},
		{name: "no folder named", rule: base, subject: Subject{Files: 1}, want: Request},
		{name: "too many at once", rule: base, subject: Subject{Folder: in.Folder, Files: 201}, want: Request},
		{name: "files not counted", rule: base, subject: Subject{Folder: in.Folder}, want: Request},
		{name: "last of the day", rule: base, subject: in, used: 800, want: Run},
		{name: "over the day", rule: base, subject: in, used: 801, want: Request},
		{name: "a count that can't be", rule: base, subject: in, used: -1, want: Request},
		{name: "no number per call", rule: base, change: func(r *Rule) { r.MaxFiles = 0 }, subject: in, want: Request},
		{name: "no number per day", rule: base, change: func(r *Rule) { r.MaxPerDay = 0 }, subject: in, want: Request},
		{name: "no folder in the rule", rule: base, change: func(r *Rule) { r.Folder = "" }, subject: in, want: Request},
		{name: "not yet ended", rule: base, change: func(r *Rule) { r.Until = now.Add(time.Second) }, subject: in, want: Run},
		{name: "ended", rule: base, change: func(r *Rule) { r.Until = now }, subject: in, want: Request},
		{name: "another caller's rule", rule: base, change: func(r *Rule) { r.CallerID = "c2" }, subject: in, want: Request},
		{name: "another origin's rule", rule: base, change: func(r *Rule) { r.Origin = Assistant }, subject: in, want: Request},
		{name: "export there", rule: exportRule, subject: Subject{Dest: root("out"), Files: 1}, want: Run},
		{name: "export below", rule: exportRule, subject: Subject{Dest: root("out", "sub"), Files: 1}, want: Request},
		{name: "export nowhere", rule: exportRule, subject: Subject{Files: 1}, want: Request},
		{name: "open below", rule: openRule, subject: Subject{Folder: root("photos", "a")}, want: Run},
		{name: "open outside", rule: openRule, subject: Subject{Folder: root("other")}, want: Request},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rule := tc.rule
			if tc.change != nil {
				tc.change(&rule)
			}
			p := Policy{Origin: Connection, CallerID: "c1", Rules: []Rule{rule}}
			got := Decide(Operation{rule.Group, Range{Ask, Allow}}, p, tc.subject, Usage{FilesToday: tc.used}, now)
			assert.Equal(t, tc.want, got.Verdict, got.Reason)
			if got.Verdict == Request && rule.CallerID == "c1" && rule.Origin == Connection {
				assert.NotEmpty(t, got.Reason, "the card says why")
			}
		})
	}
}

// An action can be narrower than its group.
func TestActionRangeBounds(t *testing.T) {
	p := Policy{Origin: Connection, CallerID: "c", Rules: []Rule{{Origin: Connection, CallerID: "c", Group: Marks, Value: Allow}}}
	got := Decide(Operation{Marks, Range{Ask, Ask}}, p, Subject{}, Usage{}, time.Now())
	assert.Equal(t, Propose, got.Verdict)
}

// The person is told that Faces is off while Photos is off.
func TestFacesAreOffWhilePhotosAre(t *testing.T) {
	for _, origin := range Origins() {
		p := Policy{Origin: origin, CallerID: "c", Rules: []Rule{{Origin: origin, CallerID: "c", Group: Photos, Value: Deny}}}
		faces := Operation{Group: Faces, Range: Range{Allow, Allow}}
		value, _ := Effective(faces, p)
		assert.Equal(t, Deny, value, origin)
		assert.Equal(t, Refuse, Decide(faces, p, Subject{}, Usage{}, time.Now()).Verdict, origin)

		p.Rules[0].Value = Allow
		value, _ = Effective(faces, p)
		assert.Equal(t, Allow, value, origin)
	}
}
