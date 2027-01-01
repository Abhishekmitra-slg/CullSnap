package actions_test

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "actions")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// scope is a caller with no session behind it.
type scope struct {
	kind   actions.Kind
	rules  []permission.Rule
	folder string
	check  error
	ids    *actions.IDs
}

func newScope() *scope { return &scope{kind: actions.Outside, ids: actions.NewIDs()} }

func (s *scope) Caller() actions.Caller {
	return actions.Caller{ID: "c1", Kind: s.kind, Name: "Test"}
}
func (s *scope) Check(context.Context) error                      { return s.check }
func (s *scope) Rules(context.Context) ([]permission.Rule, error) { return s.rules, nil }
func (s *scope) Place(context.Context) actions.Place {
	return actions.Place{Folder: s.folder, IDs: s.ids}
}

func (s *scope) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

type params struct {
	Name  string `json:"name" jsonschema:"a name"`
	Count int    `json:"count,omitempty"`
}

type answer struct {
	Said    string                `json:"said"`
	Verdict permission.Verdict    `json:"verdict"`
	Text    actions.UntrustedText `json:"untrusted_text,omitempty"`
}

func testSpec(id string, effect actions.Effect, group permission.Group) actions.Spec {
	exposure := actions.Open(
		actions.ForAssistants(permission.Ask, permission.Ask),
		actions.ForConnections(permission.Ask, permission.Ask))
	if effect == actions.Read {
		exposure = actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow))
	}
	return actions.Spec{
		ID: id, Title: "T", Description: "D", Effect: effect, Group: group,
		Folder: actions.AnyFolder, Undo: actions.UndoNone, Exposure: exposure,
	}
}

func newList(t *testing.T, all ...actions.Action) *actions.List {
	t.Helper()
	list, err := actions.NewList(all...)
	require.NoError(t, err)
	return list
}

func code(t *testing.T, err error) actions.Code {
	t.Helper()
	var public *actions.Error
	require.ErrorAs(t, err, &public)
	return public.Code
}

func TestInvoke(t *testing.T) {
	ran := 0
	hello := actions.Define(testSpec("test.hello", actions.Read, permission.Lists),
		func(_ context.Context, c *actions.Call, p params) (answer, error) {
			ran++
			switch p.Name {
			case "panic":
				panic("boom")
			case "secret":
				return answer{}, errors.New("failed to open /home/someone/photo.jpg")
			case "busy":
				return answer{}, actions.Errorf(actions.CodeBusy, "an analysis runs")
			}
			return answer{Said: p.Name, Verdict: c.Decision.Verdict}, nil
		})
	list := newList(t, hello)

	tests := []struct {
		name   string
		args   string
		change func(*scope)
		want   actions.Code // empty: it runs
	}{
		{name: "good", args: `{"name":"a","count":2}`},
		{name: "unknown field", args: `{"name":"a","more":1}`, want: actions.CodeInvalid},
		{name: "a field in other letters", args: `{"name":"a","Count":2}`, want: actions.CodeInvalid},
		{name: "missing field", args: `{}`, want: actions.CodeInvalid},
		{name: "no arguments", args: ``, want: actions.CodeInvalid},
		{name: "wrong type", args: `{"name":1}`, want: actions.CodeInvalid},
		{name: "a number too large", args: `{"name":"a","count":1e300}`, want: actions.CodeInvalid},
		{name: "not an object", args: `[1]`, want: actions.CodeInvalid},
		{name: "null", args: `null`, want: actions.CodeInvalid},
		{name: "not JSON", args: `{`, want: actions.CodeInvalid},
		{name: "no folder", args: `{"name":"a"}`, change: func(s *scope) { s.folder = "" }, want: actions.CodeFolderNeeded},
		{name: "the scope says no", args: `{"name":"a"}`, change: func(s *scope) {
			s.check = actions.Errorf(actions.CodeRefused, "over")
		}, want: actions.CodeRefused},
		{name: "switched off", args: `{"name":"a"}`, change: func(s *scope) {
			s.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Lists}}
		}, want: actions.CodeRefused},
		{name: "a caller of no known kind", args: `{"name":"a"}`, change: func(s *scope) { s.kind = "stranger" }, want: actions.CodeRefused},
		{name: "panic", args: `{"name":"panic"}`, want: actions.CodeFailed},
		{name: "a handler's own error", args: `{"name":"busy"}`, want: actions.CodeBusy},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newScope()
			s.folder = "/shoot"
			if tc.change != nil {
				tc.change(s)
			}
			before := ran
			reply, err := list.Invoke(context.Background(), s, "test_hello", []byte(tc.args))
			if tc.want == "" {
				require.NoError(t, err)
				assert.JSONEq(t, `{"said":"a","verdict":"run"}`, string(reply.JSON))
				return
			}
			assert.Equal(t, tc.want, code(t, err))
			if tc.want != actions.CodeFailed && tc.want != actions.CodeBusy {
				assert.Equal(t, before, ran, "the handler must not run")
			}
		})
	}

	s := newScope()
	s.folder = "/shoot"
	_, err := list.Invoke(context.Background(), s, "test_hello", []byte(`{"name":"secret"}`))
	assert.Equal(t, actions.CodeFailed, code(t, err))
	assert.NotContains(t, err.Error(), "someone", "other errors may hold paths")

	_, err = list.Invoke(context.Background(), s, "test_gone", nil)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

type moveParams struct {
	Files int `json:"files"`
}

func (p moveParams) Measure(_ context.Context, c *actions.Call) (permission.Subject, error) {
	return permission.Subject{Folder: c.Folder, Files: p.Files}, nil
}

func TestInvokeHoldsAStandingPermissionToItsBounds(t *testing.T) {
	spec := testSpec("test.move", actions.Move, permission.Move)
	spec.Exposure = actions.Open(
		actions.ForAssistants(permission.Ask, permission.Ask),
		actions.ForConnections(permission.Ask, permission.Allow))
	move := actions.Define(spec, func(_ context.Context, c *actions.Call, _ moveParams) (answer, error) {
		return answer{Verdict: c.Decision.Verdict}, nil
	})
	list := newList(t, move)
	folder := t.TempDir()
	s := newScope()
	s.folder = folder
	s.rules = []permission.Rule{{
		Origin: permission.Connection, CallerID: "c1", Group: permission.Move,
		Value: permission.Allow, Folder: folder, MaxFiles: 5, MaxPerDay: 10,
	}}
	for files, want := range map[int]string{5: "run", 6: "request"} {
		reply, err := list.Invoke(context.Background(), s, "test_move", []byte(`{"files":`+strconv.Itoa(files)+`}`))
		require.NoError(t, err)
		assert.Contains(t, string(reply.JSON), `"verdict":"`+want+`"`)
	}
}

type row struct {
	Text string `json:"text"`
}

type rows struct {
	Rows   []row  `json:"rows"`
	Cursor string `json:"cursor,omitempty"`
}

func (r rows) RowCount() int { return len(r.Rows) }
func (r rows) FirstRows(n int) any {
	return rows{Rows: r.Rows[:n], Cursor: strconv.Itoa(n)}
}

type sized struct {
	Rows int `json:"rows"`
	Size int `json:"size"`
}

type pictured struct {
	Count int `json:"count"`
}

func (p pictured) Pictures() []actions.Image {
	return []actions.Image{{MIMEType: "image/jpeg", Data: []byte{1, 2}}}
}

func TestResults(t *testing.T) {
	big := actions.Define(testSpec("test.rows", actions.Read, permission.Lists),
		func(_ context.Context, _ *actions.Call, p sized) (rows, error) {
			out := rows{}
			for range p.Rows {
				out.Rows = append(out.Rows, row{Text: strings.Repeat("x", p.Size)})
			}
			return out, nil
		})
	whole := actions.Define(testSpec("test.whole", actions.Read, permission.Lists),
		func(_ context.Context, _ *actions.Call, p sized) (row, error) {
			return row{Text: strings.Repeat("x", p.Size)}, nil
		})
	pictures := actions.Define(testSpec("test.picture", actions.Read, permission.Photos),
		func(_ context.Context, _ *actions.Call, _ sized) (pictured, error) { return pictured{Count: 1}, nil })
	list := newList(t, big, whole, pictures)
	s := newScope()
	s.folder = "/shoot"
	call := func(tool, args string) (actions.Reply, error) {
		return list.Invoke(context.Background(), s, tool, []byte(args))
	}

	reply, err := call("test_rows", `{"rows":1000,"size":1000}`)
	require.NoError(t, err)
	var cut rows
	require.NoError(t, json.Unmarshal(reply.JSON, &cut))
	assert.LessOrEqual(t, len(reply.JSON), 100<<10)
	assert.Equal(t, strconv.Itoa(len(cut.Rows)), cut.Cursor)
	more, err := json.Marshal(rows{Rows: append(cut.Rows, cut.Rows[0]), Cursor: cut.Cursor})
	require.NoError(t, err)
	assert.Greater(t, len(more), 100<<10, "one more row would not have fitted")

	_, err = call("test_rows", `{"rows":1,"size":200000}`)
	assert.Equal(t, actions.CodeTooLarge, code(t, err))
	_, err = call("test_whole", `{"rows":1,"size":200000}`)
	assert.Equal(t, actions.CodeTooLarge, code(t, err))

	reply, err = call("test_picture", `{"rows":0,"size":0}`)
	require.NoError(t, err)
	assert.Len(t, reply.Images, 1)
}

func TestUntrustedTextIsCutAndCleaned(t *testing.T) {
	data, err := json.Marshal(actions.UntrustedText("a\x1b[31m\u202eb\nc" + strings.Repeat("ü", 600)))
	require.NoError(t, err)
	var text string
	require.NoError(t, json.Unmarshal(data, &text))
	assert.True(t, strings.HasPrefix(text, "a[31mb\nc"), text)
	assert.Equal(t, 500, len([]rune(text)))

	// Tabs and separators of lines become spaces, and do not join words.
	data, err = json.Marshal(actions.UntrustedText("a\tb\u2028c\u2029d"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &text))
	assert.Equal(t, "a b c d", text)
}

func TestIDs(t *testing.T) {
	ids := actions.NewIDs()
	assert.Equal(t, "p1", ids.Photo("/a.jpg"))
	assert.Equal(t, "p2", ids.Photo("/b.jpg"))
	assert.Equal(t, "p1", ids.Photo("/a.jpg"))
	assert.Equal(t, "person1", ids.Person(7))
	assert.Equal(t, "group1", ids.Group("/c.jpg"))

	path, err := ids.PhotoPath("p2")
	require.NoError(t, err)
	assert.Equal(t, "/b.jpg", path)
	cluster, err := ids.PersonCluster("person1")
	require.NoError(t, err)
	assert.Equal(t, 7, cluster)
	group, err := ids.GroupKey("group1")
	require.NoError(t, err)
	assert.Equal(t, "/c.jpg", group)

	for _, bad := range []string{"", "p", "p0", "p3", "p02", "p+1", "p-1", "P1", "person1", "1", "p1 ", "/a.jpg"} {
		_, err := ids.PhotoPath(bad)
		assert.Equal(t, actions.CodeUnknownID, code(t, err), "%q", bad)
	}
}

func TestNewListRefuses(t *testing.T) {
	good := func() actions.Spec { return testSpec("test.good", actions.Read, permission.Lists) }
	handler := func(context.Context, *actions.Call, params) (answer, error) { return answer{}, nil }
	open := func(a permission.Value, b permission.Value) actions.Exposure {
		return actions.Open(actions.ForAssistants(a, b), actions.ForConnections(a, b))
	}
	tests := map[string]actions.Action{
		"an id with a capital":  actions.Closed("Test.x", "why"),
		"an id without a dot":   actions.Closed("test", "why"),
		"closed without reason": actions.Closed("test.x", ""),
		"not opened by Open":    actions.Planned(actions.Spec{ID: "test.x", Title: "T", Description: "D", Effect: actions.Read}),
		"a guarded effect": actions.Planned(func() actions.Spec {
			s := good()
			s.Effect = actions.Guard
			return s
		}()),
		"a move filed under lists": actions.Planned(func() actions.Spec {
			s := good()
			s.Effect = actions.Move
			return s
		}()),
		"wider than its group": actions.Planned(func() actions.Spec {
			s := testSpec("test.x", actions.Setting, permission.Settings)
			s.Exposure = open(permission.Ask, permission.Allow)
			return s
		}()),
		"a mark that starts without asking": actions.Planned(func() actions.Spec {
			s := testSpec("test.x", actions.Mark, permission.Marks)
			s.Exposure = open(permission.Allow, permission.Allow)
			return s
		}()),
		"starts above its most": actions.Planned(func() actions.Spec {
			s := good()
			s.Exposure = open(permission.Allow, permission.Ask)
			return s
		}()),
		"no title": actions.Planned(func() actions.Spec {
			s := good()
			s.Title = ""
			return s
		}()),
		"parameters that are no struct": actions.Define(good(),
			func(context.Context, *actions.Call, string) (answer, error) { return answer{}, nil }),
	}
	for name, a := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := actions.NewList(a)
			assert.Error(t, err)
		})
	}
	_, err := actions.NewList(actions.Define(good(), handler), actions.Closed("test.good", "why"))
	assert.ErrorContains(t, err, "second action")
	_, err = actions.NewList(actions.Closed("test.a", "why", "Do"), actions.Closed("test.b", "why", "Do"))
	assert.ErrorContains(t, err, "Do is in test.a already")
}

type inner struct {
	X int    `json:"x,omitempty"`
	Y string `json:"y,omitempty"`
}

type nested struct {
	A    inner   `json:"a"`
	List []inner `json:"list,omitempty"`
}

// A key given twice must not smuggle in what the check did not see.
func TestInvokeHandsOnOnlyWhatWasChecked(t *testing.T) {
	var got nested
	echo := actions.Define(testSpec("test.nested", actions.Read, permission.Lists),
		func(_ context.Context, _ *actions.Call, p nested) (answer, error) {
			got = p
			return answer{}, nil
		})
	list := newList(t, echo)
	s := newScope()
	s.folder = "/shoot"
	for _, args := range []string{
		`{"a":{"x":5,"y":"1","bad":1},"a":{"y":"2"}}`,
		`{"a":{"y":"2"},"list":[{"x":5,"bad":1}],"list":[{"y":"3"}]}`,
	} {
		got = nested{}
		_, err := list.Invoke(context.Background(), s, "test_nested", []byte(args))
		require.NoError(t, err)
		assert.Equal(t, inner{Y: "2"}, got.A, args)
		for _, item := range got.List {
			assert.Equal(t, inner{Y: "3"}, item, args)
		}
	}
}

// A switched-off caller costs nothing: nothing is measured for it.
func TestInvokeRefusesBeforeItMeasures(t *testing.T) {
	spec := testSpec("test.move", actions.Move, permission.Move)
	measured := false
	move := actions.Define(spec, func(context.Context, *actions.Call, watched) (answer, error) { return answer{}, nil })
	list := newList(t, move)
	s := newScope()
	s.folder = "/shoot"
	s.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Move}}
	onMeasure = func() { measured = true }
	t.Cleanup(func() { onMeasure = nil })
	_, err := list.Invoke(context.Background(), s, "test_move", nil)
	assert.Equal(t, actions.CodeRefused, code(t, err))
	assert.False(t, measured)
}

var onMeasure func()

type watched struct{}

func (watched) Measure(context.Context, *actions.Call) (permission.Subject, error) {
	if onMeasure != nil {
		onMeasure()
	}
	return permission.Subject{}, nil
}

func TestInvokeCutsWhatItRepeats(t *testing.T) {
	list := newList(t, actions.Define(testSpec("test.hello", actions.Read, permission.Lists),
		func(context.Context, *actions.Call, params) (answer, error) { return answer{}, nil }))
	s := newScope()
	s.folder = "/shoot"
	_, err := list.Invoke(context.Background(), s, "test_hello",
		[]byte(`{"name":"a","`+strings.Repeat("ü", 100_000)+`":1}`))
	assert.Equal(t, actions.CodeInvalid, code(t, err))
	assert.Less(t, len(err.Error()), 400)
	assert.True(t, utf8.ValidString(err.Error()))
}
