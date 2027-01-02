package review

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "review-test")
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

type window struct {
	asked            []string
	marked           []suggest.Change
	shown            string
	offered, changed []int64
}

func (w *window) ShownFolder() string                     { return w.shown }
func (w *window) Offered(run int64, _ string, _ []string) { w.offered = append(w.offered, run) }
func (w *window) Suggested(run int64)                     { w.changed = append(w.changed, run) }
func (w *window) Asked(id string, _ int64)                { w.asked = append(w.asked, id) }
func (w *window) Marked(_ int64, _ string, changes []suggest.Change) {
	w.marked = append(w.marked, changes...)
}

type turn struct {
	acting Acting
	err    error
}

func (t *turn) Now(context.Context) (Acting, error) { return t.acting, t.err }

type fixture struct {
	service *Service
	desk    *Desk
	turn    *turn
	window  *window
	store   *storage.SQLiteStore
	folder  string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	store, err := storage.NewSQLiteStore(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	folder := t.TempDir()
	by, err := store.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindAssistant, Ref: "claude"}, Kind: trace.RunTurn, Dir: folder,
	})
	require.NoError(t, err)
	f := &fixture{
		window: &window{shown: folder}, store: store, folder: folder,
		turn: &turn{acting: Acting{By: by, Kind: trace.KindAssistant, Ref: "claude", Folder: folder}},
	}
	f.service = New(store, f.window)
	f.desk = f.service.Desk("claude", f.turn)
	return f
}

func (f *fixture) photo(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(f.folder, name)
	require.NoError(t, os.WriteFile(path, []byte(name), 0o600))
	return path
}

func code(t *testing.T, err error) actions.Code {
	t.Helper()
	var refusal *actions.Error
	require.ErrorAs(t, err, &refusal)
	return refusal.Code
}

func TestMarkSuggestsAndNeverMarks(t *testing.T) {
	f := setup(t)
	a, b := f.photo(t, "a.jpg"), f.photo(t, "b.jpg")
	stars := 4

	marked, err := f.desk.Mark(context.Background(), f.folder, true, []actions.NewMark{
		{Files: []string{a}, Flag: actions.FlagPicked, Stars: &stars, Reason: "sharp"},
		{Files: []string{b}, Flag: actions.FlagNone},
	})
	require.NoError(t, err)
	assert.Equal(t, actions.Marked{Suggested: 1, Unchanged: 1}, marked, "not while the switch is off")
	run := f.turn.acting.By.Run()
	assert.Equal(t, []int64{run}, f.window.changed)

	selected, err := f.store.GetSelections(f.folder)
	require.NoError(t, err)
	assert.Empty(t, selected)

	found, err := f.desk.Suggestions(context.Background(), f.folder)
	require.NoError(t, err)
	assert.Equal(t, []actions.Suggestion{{File: a, Flag: actions.FlagPicked, Stars: &stars, State: suggest.Open}}, found)

	proposal, err := f.service.Proposal(run)
	require.NoError(t, err)
	assert.Equal(t, []Row{{
		Path: a, SetFlag: true, FlagTo: "pick", SetStars: true, StarsTo: 4, Flag: "none", Reason: "sharp",
		State: suggest.Open, Status: StatusFits,
	}}, proposal.Rows)
	open, err := f.service.Open(f.folder)
	require.NoError(t, err)
	assert.Equal(t, []int64{run}, open)
	require.NoError(t, f.service.EndTurn(run))
	require.NoError(t, f.service.Choose(run, []string{a}, suggest.ChoiceAccepted))

	// A file written anew is not the one that was looked at.
	require.NoError(t, os.WriteFile(a, []byte("another picture"), 0o600))
	found, err = f.desk.Suggestions(context.Background(), f.folder)
	require.NoError(t, err)
	assert.Equal(t, actions.SuggestionOutdated, found[0].State)

	require.NoError(t, f.service.Dismiss(run))
	open, err = f.service.Open(f.folder)
	require.NoError(t, err)
	assert.Empty(t, open)
}

func TestMarkRefuses(t *testing.T) {
	f := setup(t)
	a := f.photo(t, "a.jpg")
	mark := func(files ...string) []actions.NewMark {
		return []actions.NewMark{{Files: files, Flag: actions.FlagPicked}}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	over := errors.New("the turn is over")

	_, err := f.desk.Mark(context.Background(), f.folder, false, []actions.NewMark{{Files: []string{a}, Flag: "maybe"}})
	assert.Equal(t, actions.CodeInvalid, code(t, err))
	_, err = f.desk.Mark(context.Background(), f.folder, false, mark(a+".gone"))
	assert.Equal(t, actions.CodeInvalid, code(t, err))
	assert.NotContains(t, err.Error(), "a.jpg", "no file name in a refusal")
	_, err = f.desk.Mark(cancelled, f.folder, false, mark(a))
	require.ErrorIs(t, err, context.Canceled)
	_, err = f.desk.Mark(context.Background(), "/elsewhere", false, mark(a))
	assert.Equal(t, actions.CodeRefused, code(t, err))
	require.NoError(t, f.store.EndRun(f.turn.acting.By, trace.OutcomeDone, 0))
	_, err = f.desk.Mark(context.Background(), f.folder, false, mark(a))
	assert.Equal(t, actions.CodeRefused, code(t, err), "the turn ended while the call was on its way")
	f.turn.err = over
	_, err = f.desk.Mark(context.Background(), f.folder, false, mark(a))
	require.ErrorIs(t, err, over)
	_, err = f.desk.Suggestions(context.Background(), f.folder)
	require.ErrorIs(t, err, over)
	require.ErrorIs(t, f.desk.Offer(context.Background(), f.folder, []string{a}), over)
	assert.Empty(t, f.window.changed)
}

func TestOfferOnlyTheShownFolder(t *testing.T) {
	f := setup(t)
	require.NoError(t, f.desk.Offer(context.Background(), f.folder, []string{"a"}))
	assert.Len(t, f.window.offered, 1)
	f.window.shown = "/another"
	assert.Equal(t, actions.CodeRefused, code(t, f.desk.Offer(context.Background(), f.folder, []string{"a"})))
	assert.Len(t, f.window.offered, 1)
}

func TestCompare(t *testing.T) {
	// A suggestion to pick, made when the photo had no mark, or to give 4 stars.
	pick := suggest.Suggestion{SetFlag: true, FlagFrom: flagNone, FlagTo: flagPick, Flag: flagNone}
	stars := suggest.Suggestion{SetStars: true, StarsTo: 4, Flag: flagNone}
	with := func(g suggest.Suggestion, change func(*suggest.Suggestion)) suggest.Suggestion {
		change(&g)
		return g
	}
	tests := []struct {
		name string
		g    suggest.Suggestion
		want string
	}{
		{"nothing there", pick, StatusFits},
		{"marked so already", with(pick, func(g *suggest.Suggestion) { g.Flag = flagPick }), StatusDone},
		{"marked otherwise since", with(pick, func(g *suggest.Suggestion) { g.Flag = flagReject }), StatusChanged},
		{"stars given since", with(stars, func(g *suggest.Suggestion) { g.Stars = 2 }), StatusChanged},
		{"the person's flag", with(pick, func(g *suggest.Suggestion) {
			g.FlagFrom, g.Flag = flagReject, flagReject
		}), StatusYours},
		{"an assistant's own flag", with(pick, func(g *suggest.Suggestion) {
			g.FlagFrom, g.Flag, g.FlagOwn = flagReject, flagReject, true
		}), StatusFits},
		{"the person's stars", with(stars, func(g *suggest.Suggestion) { g.StarsFrom, g.Stars = 2, 2 }), StatusYours},
		{"an assistant's own stars", with(stars, func(g *suggest.Suggestion) {
			g.StarsFrom, g.Stars, g.StarsOwn = 2, 2, true
		}), StatusFits},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, compare(&tt.g))
		})
	}
}

// add asks as an assistant, each time in a turn of its own.
func add(r *Requests, caller, kind string) (string, error) {
	return r.Add(NewRequest{Caller: caller, Detail: Detail{Kind: kind}})
}

func TestRequests(t *testing.T) {
	r := NewRequests()
	now := time.Now()
	r.now = func() time.Time { return now }
	get := func(caller, id string) actions.Request {
		t.Helper()
		found, err := r.Wait(context.Background(), caller, id, 0)
		require.NoError(t, err)
		return found
	}

	id, err := add(r, "claude", "move")
	require.NoError(t, err)
	_, err = add(r, "claude", "move")
	assert.Equal(t, actions.CodeRefused, code(t, err))
	assert.Contains(t, err.Error(), id)
	export, err := add(r, "claude", "export")
	require.NoError(t, err)
	_, err = add(r, "codex", "move")
	require.NoError(t, err)

	_, err = r.Wait(context.Background(), "codex", id, 0)
	assert.Equal(t, actions.CodeInvalid, code(t, err), "another caller's request")
	assert.False(t, r.Answer("r99", actions.RequestDone, ""))

	require.True(t, r.Answer(id, actions.RequestRunning, ""))
	assert.False(t, r.Answer(id, actions.RequestDeclined, ""), "agreed to already")
	_, err = add(r, "claude", "move")
	require.Error(t, err, "work that runs is still open")

	r.Close("claude")
	assert.Equal(t, actions.RequestRunning, get("claude", id).State, "running work goes on")
	assert.Equal(t, actions.RequestClosed, get("claude", export).State)
	assert.False(t, r.Answer(export, actions.RequestDone, ""))
	require.True(t, r.Answer(id, actions.RequestFailed, "moved 0 of 3"))
	assert.Equal(t, actions.Request{State: actions.RequestFailed, Outcome: "moved 0 of 3"}, get("claude", id))

	late, err := add(r, "claude", "move")
	require.NoError(t, err)
	now = now.Add(assistantLife)
	assert.False(t, r.Answer(late, actions.RequestDone, ""))
	assert.Equal(t, actions.RequestExpired, get("claude", late).State)
	_, err = add(r, "claude", "move")
	require.NoError(t, err)
}

func TestWaitEndsWithTheAnswer(t *testing.T) {
	r := NewRequests()
	id, err := add(r, "claude", "move")
	require.NoError(t, err)

	answered := make(chan actions.Request, 1)
	go func() {
		found, waitErr := r.Wait(context.Background(), "claude", id, time.Minute)
		assert.NoError(t, waitErr)
		answered <- found
	}()
	require.True(t, r.Answer(id, actions.RequestDeclined, ""))
	select {
	case found := <-answered:
		assert.Equal(t, actions.RequestDeclined, found.State)
	case <-time.After(10 * time.Second):
		t.Fatal("the wait did not end")
	}

	other, err := add(r, "claude", "export")
	require.NoError(t, err)
	found, err := r.Wait(context.Background(), "claude", other, time.Millisecond)
	require.NoError(t, err)
	assert.Equal(t, actions.RequestWaiting, found.State)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	found, err = r.Wait(cancelled, "claude", other, time.Minute)
	require.NoError(t, err)
	assert.Equal(t, actions.RequestWaiting, found.State)
}

// Only the files asked about are looked at: a folder can lie on a slow drive.
func TestGoneAnswersForTheFilesAskedAbout(t *testing.T) {
	f := setup(t)
	kept, lost := f.photo(t, "kept.jpg"), f.photo(t, "lost.jpg")
	_, err := f.desk.Mark(context.Background(), f.folder, false, []actions.NewMark{
		{Files: []string{kept}, Flag: actions.FlagPicked}, {Files: []string{lost}, Flag: actions.FlagPicked},
	})
	require.NoError(t, err)
	run := f.turn.acting.By.Run()
	require.NoError(t, os.Remove(lost))

	gone, err := f.service.Gone(run, []string{kept})
	require.NoError(t, err)
	assert.Empty(t, gone)
	gone, err = f.service.Gone(run, []string{lost})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{lost: true}, gone)
}

func TestMarkingByItselfAndTakingItBack(t *testing.T) {
	f := setup(t)
	a, b := f.photo(t, "a.jpg"), f.photo(t, "b.jpg")
	f.turn.acting.Direct = true
	run := f.turn.acting.By.Run()

	marked, err := f.desk.Mark(context.Background(), f.folder, true, []actions.NewMark{
		{Files: []string{a}, Flag: actions.FlagPicked}, {Files: []string{b}, Flag: actions.FlagRejected},
	})
	require.NoError(t, err)
	assert.Equal(t, actions.Marked{Applied: 2}, marked)
	assert.Len(t, f.window.marked, 2)

	taken, err := f.desk.TakeBack(context.Background(), f.folder, []string{a})
	require.NoError(t, err)
	assert.Equal(t, 1, taken, "only the photo named")

	changes, err := f.service.TakeBackRun(run)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, b, changes[0].Path)
	selected, err := f.store.GetSelections(f.folder)
	require.NoError(t, err)
	assert.Empty(t, selected)
	rejected, err := f.store.GetRejectedInDirectory(f.folder)
	require.NoError(t, err)
	assert.Empty(t, rejected)
}

func TestItOnlySuggestsWithoutTheGateOrWithAnotherFolderShown(t *testing.T) {
	for name, change := range map[string]func(*fixture) (direct bool){
		"the gate says no":    func(*fixture) bool { return false },
		"another folder open": func(f *fixture) bool { f.window.shown = "/elsewhere"; return true },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.turn.acting.Direct = true
			direct := change(f)

			marked, err := f.desk.Mark(context.Background(), f.folder, direct, []actions.NewMark{
				{Files: []string{f.photo(t, "a.jpg")}, Flag: actions.FlagPicked},
			})
			require.NoError(t, err)
			assert.Equal(t, actions.Marked{Suggested: 1}, marked)
			assert.Empty(t, f.window.marked)
		})
	}
}
