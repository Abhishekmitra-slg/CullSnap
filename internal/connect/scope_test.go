package connect

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connection"
	"cullsnap/internal/filemove"
	"cullsnap/internal/permission"
	"cullsnap/internal/review"
	"cullsnap/internal/storage"
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noArgs struct{}

type done struct {
	Status string `json:"status" sees:"-"`
}

type quietWindow struct{ shown *string }

func (w quietWindow) ShownFolder() string                    { return *w.shown }
func (w quietWindow) Offered(int64, string, []string)        {}
func (w quietWindow) Suggested(int64)                        {}
func (w quietWindow) Marked(int64, string, []suggest.Change) {}
func (w quietWindow) Asked(string, int64)                    {}

// recording notes the calls that were written down, and passes them on.
type recording struct {
	*storage.SQLiteStore
	calls []string
}

func (r *recording) SaveAgentAction(run int64, action, decision string, photos int, result string) error {
	r.calls = append(r.calls, action+" "+decision+" "+result)
	return r.SQLiteStore.SaveAgentAction(run, action, decision, photos, result)
}

type scopeFixture struct {
	t       *testing.T
	scopes  *Scopes
	store   *recording
	list    *actions.List
	c       connection.Connection
	shown   string
	recent  []string
	now     time.Time
	folder  string
	photo   string
	handled func(ctx context.Context, call *actions.Call)
	used    int
}

func newScopeFixture(t *testing.T) *scopeFixture {
	t.Helper()
	f := &scopeFixture{t: t, folder: t.TempDir(), now: time.Now()}
	f.shown, f.photo = f.folder, filepath.Join(f.folder, "one.jpg")
	require.NoError(t, os.WriteFile(f.photo, []byte("photo"), 0o600))

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })
	f.store = &recording{SQLiteStore: store}
	f.c = connection.Connection{
		ID: "cabc123", Name: "Nightly script", Program: "script", Enabled: true,
		Folders: connection.FolderShown, ConsentVersion: ConsentVersion,
	}

	open := actions.Open(
		actions.ForAssistants(permission.Allow, permission.Allow),
		actions.ForConnections(permission.Allow, permission.Allow))
	asks := actions.Open(
		actions.ForAssistants(permission.Ask, permission.Ask),
		actions.ForConnections(permission.Ask, permission.Ask))
	read := func(id string) actions.Action {
		return actions.Define(actions.Spec{
			ID: id, Title: "Look", Description: "Looks.", Effect: actions.Read,
			Group: permission.Lists, Folder: actions.AnyFolder, Undo: actions.UndoNone, Exposure: open,
		}, func(ctx context.Context, call *actions.Call, _ noArgs) (done, error) {
			if f.handled != nil {
				f.handled(ctx, call)
			}
			return done{}, nil
		})
	}
	view := actions.Define(actions.Spec{
		ID: "photo.view", Title: "Look", Description: "Looks.", Effect: actions.Read, Pictures: 4,
		Group: permission.Lists, Folder: actions.AnyFolder, Undo: actions.UndoNone, Exposure: open,
	}, func(ctx context.Context, call *actions.Call, _ noArgs) (done, error) {
		if f.handled != nil {
			f.handled(ctx, call)
		}
		return done{}, nil
	})
	f.list, err = actions.NewList(view, read("photos.list"),
		actions.Define(actions.Spec{
			ID: "marks.set", Title: "Mark", Description: "Marks.", Effect: actions.Mark,
			Group: permission.Marks, Folder: actions.AnyFolder, Undo: actions.UndoHistory, Exposure: asks,
		}, func(ctx context.Context, call *actions.Call, _ noArgs) (done, error) {
			desk, ok := call.Scope.(actions.Desk)
			if !ok {
				return done{}, errors.New("no desk")
			}
			if f.handled != nil {
				f.handled(ctx, call)
			}
			_, err := desk.Mark(ctx, call.Folder, false, []actions.NewMark{{Files: []string{f.photo}, Flag: actions.FlagPicked}})
			return done{}, err
		}))
	require.NoError(t, err)

	f.scopes = NewScopes(ScopesConfig{
		Store:  f.store,
		Review: review.New(store, quietWindow{&f.shown}),
		Connection: func(id string) (connection.Connection, bool) {
			return f.c, id == f.c.ID
		},
		Used:   func(string, time.Time) { f.used++ },
		Shown:  func() string { return f.shown },
		Recent: func() ([]string, error) { return f.recent, nil },
		Now:    func() time.Time { return f.now },
	})
	t.Cleanup(func() { f.scopes.Close(context.Background()) })
	return f
}

func (f *scopeFixture) scope() *Scope {
	f.t.Helper()
	scope, err := f.scopes.For(f.c.ID)
	require.NoError(f.t, err)
	return scope
}

// call runs a tool and returns the code it was refused with, or "".
func (f *scopeFixture) call(tool string) actions.Code {
	f.t.Helper()
	_, err := f.list.Invoke(f.t.Context(), f.scope(), tool, nil)
	if err == nil {
		return ""
	}
	var refused *actions.Error
	require.ErrorAs(f.t, err, &refused)
	f.t.Log(refused.Message)
	return refused.Code
}

// invoke is call with arguments.
func (f *scopeFixture) invoke(tool string, arguments map[string]any) actions.Code {
	f.t.Helper()
	raw, err := json.Marshal(arguments)
	require.NoError(f.t, err)
	_, err = f.list.Invoke(f.t.Context(), f.scope(), tool, raw)
	if err == nil {
		return ""
	}
	var refused *actions.Error
	require.ErrorAs(f.t, err, &refused)
	f.t.Log(refused.Message)
	return refused.Code
}

func (f *scopeFixture) runs() []storage.RunRow {
	f.t.Helper()
	runs, err := f.store.AIRuns(0, 100)
	require.NoError(f.t, err)
	return runs
}

func TestAConnectionsMarksWaitAsSuggestionsUnderItsName(t *testing.T) {
	f := newScopeFixture(t)
	require.Empty(t, f.call("marks_set"))

	suggested, err := f.store.SuggestionsOfMaker(trace.KindConnection, f.c.ID, f.folder)
	require.NoError(t, err)
	require.Len(t, suggested, 1)
	assert.Equal(t, f.photo, suggested[0].Path)
	require.Len(t, f.runs(), 1)
	assert.Equal(t, []string{"marks.set propose ok"}, f.store.calls)
}

func TestAConnectionThatMayNotBeServed(t *testing.T) {
	tests := map[string]func(f *scopeFixture){
		"paused":           func(f *scopeFixture) { f.c.Enabled = false },
		"an older consent": func(f *scopeFixture) { f.c.ConsentVersion = ConsentVersion - 1 },
		"forgotten":        func(f *scopeFixture) { s := f.scope(); s.end() },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			f := newScopeFixture(t)
			change(f)
			assert.Equal(t, actions.CodeRefused, f.call("photos_list"))
			assert.Empty(t, f.runs())
		})
	}
	t.Run("paused while its call runs", func(t *testing.T) {
		f := newScopeFixture(t)
		f.handled = func(context.Context, *actions.Call) { f.c.Enabled = false }
		assert.Equal(t, actions.CodeRefused, f.call("marks_set"))
		suggested, err := f.store.SuggestionsOfMaker(trace.KindConnection, f.c.ID, f.folder)
		require.NoError(t, err)
		assert.Empty(t, suggested)
	})
	t.Run("removed", func(t *testing.T) {
		f := newScopeFixture(t)
		_, err := f.scopes.For("cother0")
		assert.ErrorIs(t, err, ErrNoConnection)
	})
}

func TestWhichFolderAConnectionSees(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "2026", "wedding")
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll(inside, 0o700))
	// A folder whose name only begins like the permitted one.
	shorter := inside[:len(inside)-1]
	require.NoError(t, os.Mkdir(shorter, 0o700))
	link := filepath.Join(root, "out")
	require.NoError(t, os.Symlink(outside, link))
	list := `["` + filepath.ToSlash(root) + `"]`

	tests := map[string]struct {
		folders string
		recent  []string
		shown   string
		want    bool
	}{
		"the one shown":              {folders: connection.FolderShown, shown: outside, want: true},
		"nothing shown":              {folders: connection.FolderShown},
		"opened before":              {folders: connection.FoldersOpened, recent: []string{root}, shown: inside, want: true},
		"never opened":               {folders: connection.FoldersOpened, recent: []string{root}, shown: outside},
		"in the list":                {folders: list, shown: inside, want: true},
		"not in the list":            {folders: list, shown: outside},
		"a link leading out of it":   {folders: list, shown: link},
		"a name that only starts so": {folders: `["` + filepath.ToSlash(shorter) + `"]`, shown: inside},
		"a list nobody understands":  {folders: "everything", shown: inside},
		"an empty list":              {folders: "[]", shown: inside},
		"a relative root":            {folders: `["."]`, shown: inside},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f := newScopeFixture(t)
			f.c.Folders, f.recent, f.shown = test.folders, test.recent, test.shown
			place := f.scope().Place(t.Context())
			if test.want {
				assert.Equal(t, test.shown, place.Folder)
			} else {
				assert.Empty(t, place.Folder)
			}
			require.NotNil(t, place.IDs)
		})
	}
}

func TestAnIDOfOneFolderNamesNoPhotoOfAnother(t *testing.T) {
	f := newScopeFixture(t)
	ids := f.scope().Place(t.Context()).IDs
	first := ids.Photo(f.photo)
	f.shown = t.TempDir()
	other := filepath.Join(f.shown, "two.jpg")
	assert.NotEqual(t, first, f.scope().Place(t.Context()).IDs.Photo(other))
	path, err := f.scope().Place(t.Context()).IDs.PhotoPath(first)
	require.NoError(t, err)
	assert.Equal(t, f.photo, path)
}

func TestRoomIsGivenBackWhereItWasTaken(t *testing.T) {
	var hour lastHour
	start := time.Unix(1_000_000*60, 0)
	require.True(t, hour.take(start, 4, 10))
	later := start.Add(30 * time.Minute)
	require.True(t, hour.take(later, 2, 10))
	hour.giveBack(start, 4)
	assert.Equal(t, 2, hour.sum(later))
	// Long after, the minute counts for nothing and must not lower the sum.
	require.True(t, hour.take(start.Add(90*time.Minute), 3, 10))
	hour.giveBack(start, 4)
	assert.Equal(t, 3, hour.sum(start.Add(90*time.Minute)))
}

func TestLimitsOfAnHour(t *testing.T) {
	t.Run("calls", func(t *testing.T) {
		f := newScopeFixture(t)
		scope := f.scope()
		for range callsPerHour {
			require.NoError(t, scope.Check(t.Context()))
		}
		assert.Equal(t, actions.CodeLimit, f.call("photos_list"))
		f.now = f.now.Add(time.Hour)
		assert.Empty(t, f.call("photos_list"))
	})
	t.Run("pictures asked for, given back when none came", func(t *testing.T) {
		f := newScopeFixture(t)
		scope := f.scope()
		scope.pictures.add(f.now, picturesPerHour-4)
		require.Empty(t, f.call("photo_view"))
		require.Empty(t, f.call("photo_view"))
		scope.pictures.add(f.now, 1)
		assert.Equal(t, actions.CodeLimit, f.call("photo_view"))
		assert.Empty(t, f.call("photos_list"))
	})
	t.Run("marks, given back when refused", func(t *testing.T) {
		f := newScopeFixture(t)
		scope := f.scope()
		scope.marks.add(f.now, marksPerHour-1)
		require.NoError(t, os.Remove(f.photo))
		assert.Equal(t, actions.CodeInvalid, f.call("marks_set"))
		require.NoError(t, os.WriteFile(f.photo, []byte("photo"), 0o600))
		assert.Empty(t, f.call("marks_set"))
		assert.Equal(t, actions.CodeLimit, f.call("marks_set"))
	})
	t.Run("calls at once", func(t *testing.T) {
		f := newScopeFixture(t)
		var codes []actions.Code
		f.handled = func(context.Context, *actions.Call) {
			codes = append(codes, f.call("photos_list"))
		}
		require.Empty(t, f.call("photos_list"))
		require.NotEmpty(t, codes)
		// The innermost call is the one too many.
		assert.Equal(t, actions.CodeBusy, codes[0])
		assert.Len(t, codes, callsAtOnce)
		f.handled = nil
		assert.Empty(t, f.call("photos_list"))
	})
}

func TestARunIsAnHourOnOneFolder(t *testing.T) {
	f := newScopeFixture(t)
	require.Empty(t, f.call("photos_list"))
	require.Empty(t, f.call("photos_list"))
	require.Len(t, f.runs(), 1)

	first := f.folder
	f.shown = t.TempDir()
	require.Empty(t, f.call("photos_list"))
	require.Len(t, f.runs(), 2)

	f.shown, f.now = first, f.now.Add(runLength)
	require.Empty(t, f.call("photos_list"))
	runs := f.runs()
	require.Len(t, runs, 3)
	ended := 0
	for _, run := range runs {
		if run.Outcome != "" {
			ended++
		}
	}
	assert.Equal(t, 2, ended)

	f.scopes.Close(context.Background())
	for _, run := range f.runs() {
		assert.Equal(t, trace.OutcomeDone, run.Outcome)
	}
	_, err := f.scopes.For(f.c.ID)
	assert.Error(t, err)
}

func TestARunEndsOnlyAfterItsLastCall(t *testing.T) {
	f := newScopeFixture(t)
	f.handled = func(context.Context, *actions.Call) {
		f.scopes.Forget(f.c.ID)
		assert.Empty(t, string(f.runs()[0].Outcome))
	}
	require.Empty(t, f.call("photos_list"))
	assert.Equal(t, trace.OutcomeDone, f.runs()[0].Outcome)
}

// A move that the person allowed is still asked about while nothing counts the
// files a connection has moved today.
func TestTheDaysFilesAreUnknown(t *testing.T) {
	f := newScopeFixture(t)
	for _, group := range []permission.Group{permission.Move, permission.Export} {
		used, err := f.scope().Usage(t.Context(), group)
		require.NoError(t, err)
		decision := permission.Decide(
			permission.Operation{Group: group, Range: permission.Range{Start: permission.Ask, Most: permission.Allow}},
			permission.Policy{Origin: permission.Connection, CallerID: f.c.ID, Rules: []permission.Rule{{
				Origin: permission.Connection, CallerID: f.c.ID, Group: group, Value: permission.Allow,
				Folder: f.folder, Dest: f.folder, MaxFiles: 10, MaxPerDay: 100,
			}}},
			permission.Subject{Folder: f.folder, Dest: f.folder, Files: 1}, used, f.now)
		assert.Equal(t, permission.Request, decision.Verdict, group)
	}
}

func (f *scopeFixture) began(ctx context.Context, dir string) (context.Context, func(actions.Ended)) {
	f.t.Helper()
	bound, ended, err := f.scope().Began(ctx, actions.Spec{ID: "photos.list"}, dir)
	require.NoError(f.t, err)
	var once sync.Once
	end := func(how actions.Ended) { once.Do(func() { ended(how) }) }
	f.t.Cleanup(func() { end(actions.Ended{}) })
	return bound, end
}

// results are those of the calls of the first run.
func (f *scopeFixture) results() (results []string) {
	f.t.Helper()
	calls, err := f.store.AgentActions(f.runs()[0].ID)
	require.NoError(f.t, err)
	for i := range calls {
		results = append(results, calls[i].Result)
	}
	return results
}

// The window may show another folder between the read and the record of it.
func TestACallIsRecordedUnderTheFolderItWorkedOn(t *testing.T) {
	for name, dir := range map[string]string{"a folder": t.TempDir(), "none needed": ""} {
		t.Run(name, func(t *testing.T) {
			f := newScopeFixture(t)
			f.began(t.Context(), dir)
			require.Len(t, f.runs(), 1)
			assert.Equal(t, dir, f.runs()[0].Dir)
		})
	}
}

func TestACallThatWasEndedCannotSuggest(t *testing.T) {
	f := newScopeFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	bound, _ := f.began(ctx, f.folder)
	acting, err := f.scope().Now(bound)
	require.NoError(t, err)
	assert.Equal(t, f.folder, acting.Folder)
	cancel()
	_, err = f.scope().Now(bound)
	assert.Error(t, err)
}

func TestAFolderTakenAwayWhileACallRuns(t *testing.T) {
	f := newScopeFixture(t)
	f.handled = func(context.Context, *actions.Call) { f.c.Folders = "[]" }
	assert.Equal(t, actions.CodeRefused, f.call("marks_set"))
	suggested, err := f.store.SuggestionsOfMaker(trace.KindConnection, f.c.ID, f.folder)
	require.NoError(t, err)
	assert.Empty(t, suggested)
}

// A run of a connection is an hour, so it takes more than one turn of an
// assistant may suggest.
func TestARunHoldsAnHoursMarks(t *testing.T) {
	f := newScopeFixture(t)
	files := make([]string, review.MarksPerTurn+1)
	for i := range files {
		files[i] = filepath.Join(f.folder, strconv.Itoa(i)+".jpg")
		require.NoError(t, os.WriteFile(files[i], nil, 0o600))
	}
	bound, _ := f.began(t.Context(), f.folder)
	marked, err := f.scope().Mark(bound, f.folder, false, []actions.NewMark{{Files: files, Flag: actions.FlagPicked}})
	require.NoError(t, err)
	assert.Positive(t, marked.Suggested)
	// The hour counts files, not shots.
	assert.Equal(t, len(files), f.scope().marks.sum(f.now))
}

func TestAClockSetBackDoesNotLockAConnectionOut(t *testing.T) {
	var hour lastHour
	now := time.Unix(1_000_000*60, 0)
	require.True(t, hour.take(now.Add(48*time.Hour+time.Minute), 10, 10))
	assert.Zero(t, hour.sum(now))
}

func TestOfferIsRefused(t *testing.T) {
	f := newScopeFixture(t)
	var refused *actions.Error
	require.ErrorAs(t, f.scope().Offer(t.Context(), f.folder, []string{f.photo}), &refused)
	assert.Equal(t, actions.CodeRefused, refused.Code)
}

func TestUseIsNotedOnceAMinute(t *testing.T) {
	f := newScopeFixture(t)
	require.Empty(t, f.call("photos_list"))
	require.Empty(t, f.call("photos_list"))
	assert.Equal(t, 1, f.used)
	f.now = f.now.Add(touchEvery)
	require.Empty(t, f.call("photos_list"))
	assert.Equal(t, 2, f.used)
}

func TestARelativeRootHoldsNothing(t *testing.T) {
	assert.False(t, below("photos", filepath.Join("photos", "2026")))
}

type someLibrary struct{ actions.Library }

// Nothing counts what a connection moves or exports, and its moves have no plan
// of their own. So it may only ask for these steps, which the person then takes
// with CullSnap's own dialogs and plan.
func TestAConnectionOnlyAsksForWhatReachesBeyondTheRecord(t *testing.T) {
	list, err := actions.Default(someLibrary{})
	require.NoError(t, err)
	asks := []permission.Group{
		permission.People, permission.Move, permission.Export, permission.Open,
		permission.Paid, permission.Bring, permission.Settings,
	}
	ready := 0
	for _, action := range list.All() {
		most := action.Operation(permission.Connection).Range.Most
		if !action.Ready() || most == permission.Deny || !slices.Contains(asks, action.Spec().Group) {
			continue
		}
		ready++
		assert.Equal(t, permission.Ask, most, action.ID())
	}
	assert.Positive(t, ready)
}

// A program that stops calling must not leave its record open.
func TestOldRunsEndWithoutAnotherCall(t *testing.T) {
	f := newScopeFixture(t)
	require.Empty(t, f.call("photos_list"))
	f.scopes.EndOld()
	assert.Empty(t, string(f.runs()[0].Outcome))
	f.now = f.now.Add(runLength)
	f.scopes.EndOld()
	assert.Equal(t, trace.OutcomeDone, f.runs()[0].Outcome)
}

// A call is answered before it is over, so the end of the app has to wait for it.
func TestClosingWaitsForACallThatStillRuns(t *testing.T) {
	f := newScopeFixture(t)
	scope := f.scope()
	_, ended := f.began(t.Context(), f.folder)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		f.scopes.Close(context.Background())
	}()
	select {
	case <-closed:
		t.Fatal("closed during a call")
	case <-time.After(100 * time.Millisecond):
	}
	ended(actions.Ended{})
	<-closed
	assert.Equal(t, trace.OutcomeDone, f.runs()[0].Outcome)
	assert.Empty(t, scope.open)
}

func TestACallThatTakesTooLongIsRecordedAsUnfinished(t *testing.T) {
	f := newScopeFixture(t)
	scope := f.scope()
	_, ended := f.began(t.Context(), f.folder)
	f.scopes.Forget(f.c.ID)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.scopes.Close(ctx)
	assert.Equal(t, trace.OutcomeDone, f.runs()[0].Outcome)
	assert.Empty(t, scope.open)
	assert.Equal(t, []string{"unfinished"}, f.results())
	ended(actions.Ended{})
	assert.Equal(t, []string{"unfinished"}, f.results(), "a late end writes nothing")
}

func TestACallNamesItsFolder(t *testing.T) {
	f := newScopeFixture(t)
	scope := f.scope()
	other := t.TempDir()

	_, err := scope.PlaceAt(t.Context(), other)
	assertCode(t, actions.CodeRefused, err)
	_, err = scope.PlaceAt(t.Context(), "photos")
	assertCode(t, actions.CodeInvalid, err)
	_, err = scope.PlaceAt(t.Context(), filepath.Join(f.folder, "one.jpg"))
	assertCode(t, actions.CodeRefused, err)
	place, err := scope.PlaceAt(t.Context(), f.folder+string(filepath.Separator))
	require.NoError(t, err)
	assert.Equal(t, f.folder, place.Folder)

	f.recent = []string{other}
	f.c.Folders = connection.FoldersOpened
	place, err = scope.PlaceAt(t.Context(), other)
	require.NoError(t, err)
	assert.Equal(t, other, place.Folder)
}

func TestACallThroughTheListWorksOnTheNamedFolder(t *testing.T) {
	f := newScopeFixture(t)
	other := t.TempDir()
	f.recent, f.c.Folders = []string{other}, connection.FoldersOpened
	require.Empty(t, f.invoke("photos_list", map[string]any{actions.FolderParam: other}))
	require.Len(t, f.runs(), 1)
	assert.Equal(t, other, f.runs()[0].Dir)
	assert.Equal(t, actions.CodeInvalid, f.invoke("photos_list", map[string]any{actions.FolderParam: 7}))
}

func TestAHungDriveHoldsOneCallOnly(t *testing.T) {
	released := make(chan struct{})
	defer close(released)
	l := &looks{within: 50 * time.Millisecond}
	hang := func() (string, bool) { <-released; return "", false }
	_, _, err := l.at(t.Context(), "/drive", hang)
	assertCode(t, actions.CodeFolderSlow, err)
	l.byDir["/drive"].started = time.Now().Add(-time.Minute)
	start := time.Now()
	_, _, err = l.at(t.Context(), "/drive", func() (string, bool) { t.Error("a second look"); return "", false })
	assertCode(t, actions.CodeFolderSlow, err)
	assert.Less(t, time.Since(start), 40*time.Millisecond)
	known, ok, err := l.at(t.Context(), "/other", func() (string, bool) { return "/other", true })
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "/other", known)
}

func assertCode(t *testing.T, want actions.Code, err error) {
	t.Helper()
	var public *actions.Error
	require.ErrorAs(t, err, &public)
	assert.Equal(t, want, public.Code)
}

// A path outside the permitted folders is refused by its name, before the disk
// is asked what it is: the link here does lead to a permitted folder.
func TestAFolderIsComparedByNameFirst(t *testing.T) {
	f := newScopeFixture(t)
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, f.folder, link)
	_, err := f.scope().PlaceAt(t.Context(), link)
	assertCode(t, actions.CodeRefused, err)
}

// Marks are filed by path, so a folder must get the same name however a program
// writes it.
func TestASubfolderIsNamedAsCullSnapNamesItsFolder(t *testing.T) {
	f := newScopeFixture(t)
	// The temporary folder itself can be written in two ways: through a link on
	// macOS, with a short name on Windows.
	folder, err := filepath.EvalSymlinks(f.folder)
	require.NoError(t, err)
	f.folder = folder
	require.NoError(t, os.Mkdir(filepath.Join(f.folder, "sub"), 0o700))
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, f.folder, link)
	symlink(t, filepath.Join(f.folder, "sub"), filepath.Join(f.folder, "inner"))
	f.shown = link
	want := filepath.Join(link, "sub")
	for _, named := range []string{
		want, filepath.Join(link, "inner"), filepath.Join(f.folder, "sub"), filepath.Join(f.folder, "inner"),
	} {
		place, err := f.scope().PlaceAt(t.Context(), named)
		require.NoError(t, err, named)
		assert.Equal(t, want, place.Folder, named)
	}
	place, err := f.scope().PlaceAt(t.Context(), f.folder)
	require.NoError(t, err)
	assert.Equal(t, link, place.Folder)
}

func TestTheFoldersForRejectsAndDuplicatesAreRefused(t *testing.T) {
	f := newScopeFixture(t)
	for _, own := range []string{filemove.RejectsFolder, filemove.DuplicatesFolder} {
		dir := filepath.Join(f.folder, own, "sub")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		_, err := f.scope().PlaceAt(t.Context(), dir)
		assertCode(t, actions.CodeRefused, err)
		_, err = f.scope().PlaceAt(t.Context(), filepath.Dir(dir))
		assertCode(t, actions.CodeRefused, err)
	}
}

func TestADeadDriveOfAnotherFolderHoldsNothingUp(t *testing.T) {
	f := newScopeFixture(t)
	dead := t.TempDir()
	f.recent, f.c.Folders = []string{dead, f.folder}, connection.FoldersOpened
	scope := f.scope()
	// A look at the dead folder that began long ago and never ends.
	scope.roots.byDir = map[string]*look{dead: {started: time.Now().Add(-time.Hour), done: make(chan struct{})}}

	place, err := scope.PlaceAt(t.Context(), f.folder)
	require.NoError(t, err)
	assert.Equal(t, f.folder, place.Folder)
	_, err = scope.PlaceAt(t.Context(), dead)
	assertCode(t, actions.CodeFolderSlow, err)
}

// A look that has only just begun is still waited for, so a call must not start
// on the folders it has no need of.
func TestACallWaitsForNoOtherFolder(t *testing.T) {
	f := newScopeFixture(t)
	dead := t.TempDir()
	f.recent, f.c.Folders = []string{dead, f.folder}, connection.FoldersOpened
	scope := f.scope()
	scope.roots.within = time.Minute
	scope.roots.byDir = map[string]*look{dead: {started: time.Now(), done: make(chan struct{})}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	start := time.Now()
	place, err := scope.PlaceAt(ctx, f.folder)
	require.NoError(t, err)
	assert.Equal(t, f.folder, place.Folder)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestAScopeLimitsItsLooks(t *testing.T) {
	f := newScopeFixture(t)
	scope := f.scope()
	scope.paths.byDir = map[string]*look{}
	for i := range hangingLooks {
		scope.paths.byDir[strconv.Itoa(i)] = &look{started: time.Now(), done: make(chan struct{})}
	}
	_, err := scope.PlaceAt(t.Context(), f.folder)
	assertCode(t, actions.CodeFolderSlow, err)
}

func TestASubfolderInOtherLettersIsNamedAsTheDiskListsIt(t *testing.T) {
	f := newScopeFixture(t)
	require.NoError(t, os.Mkdir(filepath.Join(f.folder, "sub"), 0o700))
	other := filepath.Join(f.folder, "SUB")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this disk tells the case of letters apart")
	}
	place, err := f.scope().PlaceAt(t.Context(), other)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(f.folder, "sub"), place.Folder)
}

func TestOnlySoManyLooksWaitOnDisks(t *testing.T) {
	released := make(chan struct{})
	defer close(released)
	l := &looks{within: time.Millisecond, most: hangingLooks}
	var started sync.WaitGroup
	hang := func() (string, bool) { started.Done(); <-released; return "", false }
	started.Add(hangingLooks)
	for i := range hangingLooks {
		_, _, err := l.at(t.Context(), "/drive/"+strconv.Itoa(i), hang)
		assertCode(t, actions.CodeFolderSlow, err)
	}
	started.Wait()
	_, _, err := l.at(t.Context(), "/drive/more", func() (string, bool) { t.Error("one look too many"); return "", false })
	assertCode(t, actions.CodeFolderSlow, err)
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skip("links cannot be made here:", err)
	}
}

// Without this a script gets no paths at all.
func TestACallOfAConnectionIsGivenPaths(t *testing.T) {
	f := newScopeFixture(t)
	named := false
	f.handled = func(_ context.Context, call *actions.Call) { named = call.Names }
	require.Empty(t, f.invoke("photos_list", map[string]any{}))
	assert.True(t, named)
}

// A list of recent folders gives the path of those the connection may see alone.
func TestAFolderIsPermittedAsTheConnectionSaysOnly(t *testing.T) {
	f := newScopeFixture(t)
	other := t.TempDir()
	f.recent = []string{f.folder, other}

	permitted := func(folders string) (shown, opened bool) {
		f.c.Folders = folders
		return f.scope().Permitted(t.Context(), f.folder), f.scope().Permitted(t.Context(), other)
	}
	shown, opened := permitted(connection.FolderShown)
	assert.True(t, shown)
	assert.False(t, opened)
	shown, opened = permitted(connection.FoldersOpened)
	assert.True(t, shown)
	assert.True(t, opened)
	picked, err := json.Marshal([]string{other})
	require.NoError(t, err)
	shown, opened = permitted(string(picked))
	assert.False(t, shown)
	assert.True(t, opened)
}
