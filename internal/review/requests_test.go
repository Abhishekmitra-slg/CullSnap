package review

import (
	"cullsnap/internal/actions"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newClockedRequests() (*Requests, *time.Time) {
	r := NewRequests()
	now := time.Now()
	r.now = func() time.Time { return now }
	return r, &now
}

func of(caller, kind string, turn int64, files ...string) NewRequest {
	return NewRequest{Caller: caller, Turn: turn, Detail: Detail{Kind: kind, Folder: "/f", Files: files}}
}

func refusedAs(t *testing.T, r *Requests, n NewRequest, want actions.Code) {
	t.Helper()
	_, err := r.Add(n)
	require.Error(t, err)
	assert.Equal(t, want, code(t, err))
}

func decline(t *testing.T, r *Requests, n NewRequest) {
	t.Helper()
	id, err := r.Add(n)
	require.NoError(t, err)
	require.True(t, r.Answer(id, actions.RequestDeclined, ""))
}

func TestAnAssistantIsNotAskedAgainAfterANo(t *testing.T) {
	r, _ := newClockedRequests()
	decline(t, r, of("claude", actions.AskExport, 1, "a"))

	refusedAs(t, r, of("claude", actions.AskExport, 1, "b"), actions.CodeRefused) // the same turn
	refusedAs(t, r, of("claude", actions.AskExport, 2, "a"), actions.CodeRefused) // the same photos
	_, err := r.Add(of("claude", actions.AskRejects, 1, "a"))
	require.NoError(t, err, "another kind")
	_, err = r.Add(of("claude", actions.AskExport, 2, "b"))
	require.NoError(t, err, "other photos in a later turn")

	r.Close("claude")
	_, err = r.Add(of("claude", actions.AskExport, 3, "a"))
	require.NoError(t, err, "a new conversation")
}

func TestAProgramIsRefusedTheGroupForAnHour(t *testing.T) {
	r, now := newClockedRequests()
	program := func(kind string) NewRequest {
		n := of("c1", kind, 0)
		n.Outside = true
		return n
	}
	decline(t, r, program(actions.AskRejects))
	r.Close("c1") // pausing does not lift it

	refusedAs(t, r, program(actions.AskSimilar), actions.CodeRefused)
	_, err := r.Add(program(actions.AskExport))
	require.NoError(t, err)
	*now = now.Add(noFor)
	_, err = r.Add(program(actions.AskSimilar))
	require.NoError(t, err)
}

func TestLimitsOfRequests(t *testing.T) {
	r, _ := newClockedRequests()
	for _, kind := range []string{"a", "b", "c"} {
		_, err := r.Add(of("claude", kind, 1))
		require.NoError(t, err)
	}
	refusedAs(t, r, of("claude", "d", 1), actions.CodeLimit)

	r, now := newClockedRequests()
	ask := func(n NewRequest) {
		t.Helper()
		id, err := r.Add(n)
		require.NoError(t, err)
		require.True(t, r.Answer(id, actions.RequestDone, ""))
	}
	for i := range perTurn {
		ask(of("claude", strconv.Itoa(i), 1))
	}
	refusedAs(t, r, of("claude", "more", 1), actions.CodeLimit)
	ask(of("claude", "more", 2))

	program := of("c1", "k", 0)
	program.Outside = true
	for range perHour {
		ask(program)
	}
	refusedAs(t, r, program, actions.CodeLimit)
	*now = now.Add(time.Hour)
	ask(program)
}

func TestWhatWaitsAndWhatTheWindowSettles(t *testing.T) {
	r, now := newClockedRequests()
	first, err := r.Add(of("claude", actions.AskExport, 1, "a"))
	require.NoError(t, err)
	program := of("c1", actions.AskRejects, 0)
	program.Outside = true
	second, err := r.Add(program)
	require.NoError(t, err)

	waiting := r.Waiting()
	require.Len(t, waiting, 2)
	assert.Equal(t, []string{first, second}, []string{waiting[0].ID, waiting[1].ID})

	assert.Equal(t, []string{first}, r.Settle("done", func(d Detail) bool { return d.Kind == actions.AskExport }))

	*now = now.Add(assistantLife)
	require.Len(t, r.Waiting(), 1, "a program's request waits a day")
	*now = now.Add(programLife)
	assert.Empty(t, r.Waiting())
}

func TestANoToOnePersonOrNameIsNotANoToAnother(t *testing.T) {
	r, _ := newClockedRequests()
	naming := func(turn int64, person int, name string) NewRequest {
		n := of("claude", actions.AskName, turn)
		n.People, n.Name = []int{person}, name
		return n
	}
	decline(t, r, naming(1, 1, "Asha"))
	refusedAs(t, r, naming(2, 1, "Asha"), actions.CodeRefused)
	for _, other := range []NewRequest{naming(2, 2, "Asha"), naming(2, 1, "Ben")} {
		id, err := r.Add(other)
		require.NoError(t, err)
		require.True(t, r.Answer(id, actions.RequestDone, "Done"))
	}
}
