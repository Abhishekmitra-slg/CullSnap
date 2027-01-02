package actions_test

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// desk is a caller that things can be put before the person for.
type desk struct {
	*scope
	mu          sync.Mutex
	marks       []actions.NewMark
	direct      bool
	offered     []string
	suggestions []actions.Suggestion
	waits       []time.Duration
	hold        chan struct{} // while set, a waiting Request holds until it is closed
	refuse      error
	asked       actions.Ask
}

func (d *desk) Ask(_ context.Context, _ string, ask actions.Ask) (string, error) {
	d.asked = ask
	return "r1", nil
}

func (d *desk) Mark(_ context.Context, folder string, direct bool, marks []actions.NewMark) (actions.Marked, error) {
	if d.refuse != nil {
		return actions.Marked{}, d.refuse
	}
	d.marks, d.direct = marks, direct
	return actions.Marked{Suggested: len(marks)}, nil
}

func (d *desk) TakeBack(context.Context, string, []string) (int, error) { return 0, nil }

func (d *desk) Suggestions(context.Context, string) ([]actions.Suggestion, error) {
	return d.suggestions, nil
}

func (d *desk) Offer(_ context.Context, _ string, files []string) error {
	d.offered = files
	return nil
}

func (d *desk) Request(_ context.Context, id string, wait time.Duration) (actions.Request, error) {
	if id != "r1" {
		return actions.Request{}, actions.Errorf(actions.CodeUnknownID, "there is no request %s", "with this id")
	}
	d.mu.Lock()
	d.waits = append(d.waits, wait)
	d.mu.Unlock()
	if wait > 0 && d.hold != nil {
		d.hold <- struct{}{}
		<-d.hold
	}
	return actions.Request{State: actions.RequestDone, Outcome: "moved 2 of 2"}, nil
}

// newDesk is a caller of the made-up shoot, which has seen its photos.
func newDesk(t *testing.T) (*caller, *desk) {
	t.Helper()
	c := newCaller(t)
	c.ok("photos_list", "{}")
	d := &desk{scope: c.scope}
	return c, d
}

func (c *caller) at(d *desk, tool, args string) (string, error) {
	c.t.Helper()
	reply, err := c.list.Invoke(context.Background(), d, tool, []byte(args))
	assert.NotContains(c.t, string(reply.JSON), secretName, "%s names a file", tool)
	return string(reply.JSON), err
}

func TestMarksSet(t *testing.T) {
	c, d := newDesk(t)
	answer, err := c.at(d, "marks_set", `{"photos":[
		{"id":"p1","flag":"rejected","reason":"first"},
		{"id":"p3","stars":0,"reason":"  two\nlines\u0000 `+strings.Repeat("x", 300)+`"},
		{"id":"p1","flag":"picked","stars":5,"reason":"second thoughts"}]}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"waiting_for_the_person":2,"marked":0,"already_so":0}`, answer)
	require.Len(t, d.marks, 2)
	assert.False(t, d.direct)
	assert.Equal(t, []string{file("-beach.jpg"), file("-beach.raf")}, d.marks[0].Files, "both files of a pair")
	assert.Equal(t, actions.FlagPicked, d.marks[0].Flag, "the later mark of a photo counts")
	assert.Equal(t, 5, *d.marks[0].Stars)
	assert.Equal(t, 0, *d.marks[1].Stars)
	assert.Len(t, []rune(d.marks[1].Reason), 198)
	assert.True(t, strings.HasPrefix(d.marks[1].Reason, "two lines x"), d.marks[1].Reason)

	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Marks, Value: permission.Allow}}
	_, err = c.at(d, "marks_set", `{"photos":[{"id":"p2","flag":"none","reason":"r"}]}`)
	require.NoError(t, err)
	assert.True(t, d.direct, "the person lets this program mark by itself")
}

func TestMarksSetRefusesTheWholeCall(t *testing.T) {
	good := `{"id":"p1","flag":"picked","reason":"r"},`
	for entry, want := range map[string]actions.Code{
		`{"id":"p2","flag":"kept","reason":"r"}`:   actions.CodeInvalid,
		`{"id":"p2","stars":6,"reason":"r"}`:       actions.CodeInvalid,
		`{"id":"p2","stars":-1,"reason":"r"}`:      actions.CodeInvalid,
		`{"id":"p2","reason":"r"}`:                 actions.CodeInvalid,
		`{"id":"p2","flag":"picked","reason":" "}`: actions.CodeInvalid,
		`{"id":"p2","flag":"picked"}`:              actions.CodeInvalid,
		`{"id":"p9","flag":"picked","reason":"r"}`: actions.CodeUnknownID,
	} {
		c, d := newDesk(t)
		_, err := c.at(d, "marks_set", `{"photos":[`+good+entry+`]}`)
		assert.Equal(t, want, code(t, err), entry)
		assert.Nil(t, d.marks, entry)
	}

	c, d := newDesk(t)
	for _, args := range []string{`{"photos":[]}`, `{"photos":[` + strings.Repeat(good, 500) + strings.TrimSuffix(good, ",") + `]}`} {
		_, err := c.at(d, "marks_set", args)
		assert.Equal(t, actions.CodeInvalid, code(t, err))
	}

	d.refuse = actions.Errorf(actions.CodeLimit, "no more today")
	_, err := c.at(d, "marks_set", `{"photos":[`+strings.TrimSuffix(good, ",")+`]}`)
	assert.Equal(t, actions.CodeLimit, code(t, err))

	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Marks, Value: permission.Deny}}
	_, err = c.at(d, "marks_set", `{"photos":[`+strings.TrimSuffix(good, ",")+`]}`)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestSuggestionsList(t *testing.T) {
	c, d := newDesk(t)
	three := 3
	d.suggestions = []actions.Suggestion{
		{File: file("-beach.jpg"), Flag: actions.FlagPicked, State: actions.SuggestionOpen},
		{File: file("-beach.raf"), Flag: actions.FlagPicked, State: actions.SuggestionOpen},
		{File: file("-gone.jpg"), Flag: actions.FlagPicked, State: actions.SuggestionOpen},
		{File: file("-dunes.jpg"), Stars: &three, State: actions.SuggestionApplied},
		{File: file("-beach.jpg"), Flag: actions.FlagRejected, State: actions.SuggestionReplaced},
	}
	answer, err := c.at(d, "suggestions_list", "{}")
	require.NoError(t, err)
	assert.JSONEq(t, `{"total":3,"suggestions":[
		{"id":"p1","flag":"picked","state":"open"},
		{"id":"p2","stars":3,"state":"applied"},
		{"id":"p1","flag":"rejected","state":"replaced"}]}`, answer)

	answer, err = c.at(d, "suggestions_list", `{"limit":1,"cursor":"1"}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"total":3,"next_cursor":"2","suggestions":[{"id":"p2","stars":3,"state":"applied"}]}`, answer)

	for _, args := range []string{`{"limit":101}`, `{"cursor":"x"}`} {
		_, err = c.at(d, "suggestions_list", args)
		assert.Equal(t, actions.CodeInvalid, code(t, err), args)
	}
}

func TestWindowShowOnlyOffers(t *testing.T) {
	c, d := newDesk(t)
	answer, err := c.at(d, "window_show", `{"ids":["p3","p1","p3"]}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"offered":2}`, answer)
	assert.Equal(t, []string{file("-boat.jpg"), file("-beach.jpg")}, d.offered)

	_, err = c.at(d, "window_show", `{"ids":[]}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err))
}

func TestRequestsStatusWaitsForOneCallOfACaller(t *testing.T) {
	c, d := newDesk(t)
	d.hold = make(chan struct{})
	first := make(chan error)
	go func() {
		_, err := c.list.Invoke(context.Background(), d, "requests_status", []byte(`{"request":"r1"}`))
		first <- err
	}()
	<-d.hold // the first call is waiting

	answer, err := c.at(d, "requests_status", `{"request":"r1"}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"request":"r1","status":"done","outcome":"moved 2 of 2"}`, answer)
	d.hold <- struct{}{}
	require.NoError(t, <-first)
	assert.Equal(t, []time.Duration{20 * time.Second, 0}, d.waits)

	d.hold = nil
	_, err = c.at(d, "requests_status", `{"request":"r1"}`)
	require.NoError(t, err)
	assert.Equal(t, 20*time.Second, d.waits[2], "the next call waits again")

	_, err = c.at(d, "requests_status", `{"request":"r9"}`)
	assert.Equal(t, actions.CodeUnknownID, code(t, err))
}

func TestACallerWithoutADeskIsRefused(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	for tool, args := range map[string]string{
		"marks_set":        `{"photos":[{"id":"p1","flag":"picked","reason":"r"}]}`,
		"suggestions_list": "{}",
		"window_show":      `{"ids":["p1"]}`,
		"requests_status":  `{"request":"r1"}`,
	} {
		_, _, err := c.call(tool, args)
		assert.Equal(t, actions.CodeRefused, code(t, err), tool)
	}
}
