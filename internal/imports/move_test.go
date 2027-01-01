package imports_test

import (
	"context"
	"cullsnap/internal/imports"
	"cullsnap/internal/storage"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var oldTime = time.Date(2020, 5, 17, 10, 30, 0, 0, time.UTC)

type env struct {
	t             *testing.T
	base, old, to string // test folder, old imports folder, imports folder
	db            string
	store         *storage.SQLiteStore
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	e := &env{
		t:    t,
		base: base,
		old:  filepath.Join(base, "cache", "imports"),
		to:   filepath.Join(base, "Pictures", "CullSnap Imports"),
		db:   filepath.Join(base, "cullsnap.db"),
	}
	require.NoError(t, os.MkdirAll(e.old, 0o755))
	e.open()
	t.Cleanup(func() { _ = e.store.Close() })
	return e
}

func (e *env) open() {
	store, err := storage.NewSQLiteStore(e.db)
	require.NoError(e.t, err)
	e.store = store
}

// restart closes the database and opens it again.
func (e *env) restart() {
	require.NoError(e.t, e.store.Close())
	e.open()
}

func (e *env) mover() *imports.Mover {
	root := func() (string, error) { return e.to, os.MkdirAll(e.to, 0o755) }
	return imports.NewMover(e.store, root, []string{e.old}, filepath.Join(e.base, "config", "move.lock"), nil)
}

// copyOnly makes renaming a source folder fail, as between two disks.
func (e *env) copyOnly(m *imports.Mover) *imports.Mover {
	var previous imports.Ops
	previous = m.Replace(imports.Ops{Rename: func(from, to string) error {
		if filepath.Dir(from) == e.old {
			return errors.New("cross-device link")
		}
		return previous.Rename(from, to)
	}})
	return m
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	require.NoError(t, os.Chtimes(path, oldTime, oldTime))
}

func join(dir, rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }

// tree returns the files below dir with their content, by slash path.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return nil
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(content)
		return err
	})
	require.NoError(t, err)
	return files
}

var device = map[string]string{
	"a.jpg":            "photo a",
	"a.xmp":            "sidecar",
	"clip.mov":         "video",
	"sub/deep/b.heic":  "photo b",
	"duplicates/c.jpg": "photo c",
	"notes.unknown":    "",
}

func (e *env) addDevice(name string, files map[string]string) string {
	dir := filepath.Join(e.old, name)
	for rel, content := range files {
		write(e.t, join(dir, rel), content)
	}
	return dir
}

func (e *env) rows() []imports.Move {
	rows, err := e.store.Pending()
	require.NoError(e.t, err)
	return rows
}

func (e *env) noHidden() {
	found, err := filepath.Glob(filepath.Join(e.to, imports.HiddenPrefix+"*"))
	require.NoError(e.t, err)
	assert.Empty(e.t, found, "unfinished copies left")
}

// runAll does what a start and then "Move now" do.
func runAll(t *testing.T, m *imports.Mover) imports.Result {
	t.Helper()
	ctx := context.Background()
	first, err := m.MoveByRename(ctx)
	require.NoError(t, err)
	second, err := m.MoveByCopy(ctx, nil)
	require.NoError(t, err)
	third, err := m.ClearSources(ctx)
	require.NoError(t, err)
	return imports.Result{
		Moved:    append(first.Moved, second.Moved...),
		Problems: append(append(first.Problems, second.Problems...), third.Problems...),
	}
}

func TestMoveByRename(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", device)
	require.NoError(t, e.store.SaveRating(actor(e.store), join(source, "a.jpg"), 5))

	res, err := e.mover().MoveByRename(context.Background())
	require.NoError(t, err)
	target := filepath.Join(e.to, "phone")
	assert.Equal(t, []imports.MovedFolder{{From: source, To: target}}, res.Moved)
	assert.Empty(t, res.NeedCopy)
	assert.Empty(t, res.Problems)
	assert.Equal(t, device, tree(t, target))
	assert.NoDirExists(t, source)
	assert.Empty(t, e.rows())
	ratings, err := e.store.GetRatingsInDirectory(target)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{join(target, "a.jpg"): 5}, ratings)
}

func TestNothingToMoveCreatesNothing(t *testing.T) {
	e := newEnv(t)
	res := runAll(t, e.mover())
	assert.Equal(t, imports.Result{}, res)
	assert.NoDirExists(t, e.to)
}

// A folder that waits for the user must not be linked to a name in the imports
// folder: a new import from the same device takes that name.
func TestNewImportWhileFolderWaits(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "old"})
	require.NoError(t, e.store.SaveRating(actor(e.store), join(source, "a.jpg"), 1))
	m := e.copyOnly(e.mover())
	res, err := m.MoveByRename(context.Background())
	require.NoError(t, err)
	require.Len(t, res.NeedCopy, 1)

	imported := filepath.Join(e.to, "phone")
	write(t, join(imported, "a.jpg"), "new")
	require.NoError(t, e.store.SaveRating(actor(e.store), join(imported, "a.jpg"), 5))
	require.NoError(t, os.RemoveAll(source)) // the system empties the cache

	res = runAll(t, m)
	assert.Empty(t, res.Moved)
	ratings, err := e.store.GetRatingsInDirectory(imported)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{join(imported, "a.jpg"): 5}, ratings)
}

func TestCopyRoute(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", device)
	require.NoError(t, os.Chmod(join(source, "a.jpg"), 0o444))
	m := e.copyOnly(e.mover())

	res, err := m.MoveByRename(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.Moved)
	require.Len(t, res.NeedCopy, 1)
	assert.Equal(t, len(device), res.NeedCopy[0].Files)
	assert.Equal(t, device, tree(t, source), "MoveByRename copies and deletes nothing")
	assert.Empty(t, tree(t, e.to))
	waiting, err := e.mover().Waiting(e.to)
	require.NoError(t, err)
	assert.Equal(t, res.NeedCopy, waiting)

	var done, total int64
	res, err = m.MoveByCopy(context.Background(), func(d, all int64) { done, total = d, all })
	require.NoError(t, err)
	require.Empty(t, res.Problems)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, res.NeedCopy, []imports.WaitingFolder(nil))
	assert.Equal(t, total, done)
	assert.Equal(t, waiting[0].Bytes, total)
	target := res.Moved[0].To
	assert.Equal(t, device, tree(t, target))
	assert.Equal(t, device, tree(t, source), "only ClearSources deletes")
	for rel := range device {
		info, err := os.Stat(join(target, rel))
		require.NoError(t, err)
		assert.True(t, info.ModTime().Equal(oldTime), "%s has time %v", rel, info.ModTime())
	}
	info, err := os.Stat(join(target, "a.jpg"))
	require.NoError(t, err)
	assert.Zero(t, info.Mode().Perm()&0o222, "read-only is kept")
	waiting, err = e.mover().Waiting(e.to)
	require.NoError(t, err)
	assert.Empty(t, waiting)

	res, err = e.mover().ClearSources(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.Problems)
	assert.NoDirExists(t, source)
	assert.Empty(t, e.rows())
	e.noHidden()
}

func TestCrashAtEveryStep(t *testing.T) {
	files := map[string]string{"a.jpg": "photo a", "sub/b.jpg": "photo b", "empty": ""}
	for _, route := range []string{"rename", "copy"} {
		t.Run(route, func(t *testing.T) {
			for limit := 0; ; limit++ {
				e := newEnv(t)
				sources := []string{e.addDevice("one", files), e.addDevice("two", map[string]string{"c.jpg": "photo c"})}
				require.NoError(t, e.store.SaveRating(actor(e.store), join(sources[0], "sub/b.jpg"), 3))
				require.NoError(t, e.store.AddRecent(e.old))

				m := e.mover()
				if route == "copy" {
					e.copyOnly(m)
				}
				changes := m.CrashAfter(limit)
				ctx := context.Background()
				_, _ = m.MoveByRename(ctx)
				_, _ = m.MoveByCopy(ctx, nil)
				_, _ = m.ClearSources(ctx)
				stopped := changes() >= limit

				everything := slices.Collect(maps.Values(tree(t, e.base)))
				for _, content := range []string{"photo a", "photo b", "photo c"} {
					require.Contains(t, everything, content, "limit %d", limit)
				}

				e.restart()
				next := e.mover()
				if route == "copy" {
					e.copyOnly(next)
				}
				res := runAll(t, next)
				require.Empty(t, res.Problems, "limit %d", limit)
				require.Empty(t, e.rows(), "limit %d", limit)
				e.noHidden()
				require.Equal(t, files, tree(t, filepath.Join(e.to, "one")), "limit %d", limit)
				require.Equal(t, map[string]string{"c.jpg": "photo c"}, tree(t, filepath.Join(e.to, "two")), "limit %d", limit)
				for _, source := range sources {
					require.NoDirExists(t, source, "limit %d", limit)
				}
				ratings, err := e.store.GetRatingsInDirectory(e.to)
				require.NoError(t, err)
				require.Equal(t, map[string]int{join(e.to, "one/sub/b.jpg"): 3}, ratings, "limit %d", limit)
				recents, err := e.store.GetRecents()
				require.NoError(t, err)
				require.Equal(t, []string{e.to}, recents, "limit %d", limit)

				if !stopped {
					t.Logf("%s route: stopped after each of %d changes", route, limit)
					return
				}
			}
		})
	}
}

func TestNames(t *testing.T) {
	names := []string{"my_phone", "my%phone", "myXphone", "phone", "phone 2", "Téléphone 写真"}
	if runtime.GOOS == "linux" {
		names = append(names, "Phone") // another folder only where case matters
	}
	for _, route := range []string{"rename", "copy"} {
		t.Run(route, func(t *testing.T) {
			e := newEnv(t)
			write(t, join(e.to, "phone/new.jpg"), "a newer import")
			write(t, filepath.Join(e.to, "my_phone"), "a file")
			for i, name := range names {
				dir := e.addDevice(name, map[string]string{"p.jpg": name})
				require.NoError(t, e.store.SaveRating(actor(e.store), join(dir, "p.jpg"), i%5+1))
				require.NoError(t, e.store.SaveSelection(actor(e.store), join(dir, "p.jpg"), dir, true))
			}
			m := e.mover()
			if route == "copy" {
				e.copyOnly(m)
			}
			res := runAll(t, m)
			require.Empty(t, res.Problems)
			require.Len(t, res.Moved, len(names))

			assert.Equal(t, map[string]string{"new.jpg": "a newer import"}, tree(t, filepath.Join(e.to, "phone")), "never merged")
			targets := map[string]string{}
			for _, moved := range res.Moved {
				targets[filepath.Base(moved.From)] = moved.To
			}
			assert.Equal(t, filepath.Join(e.to, "my_phone (2)"), targets["my_phone"])
			assert.Equal(t, filepath.Join(e.to, "phone (2)"), targets["phone"])
			for i, name := range names {
				photo := join(targets[name], "p.jpg")
				ratings, err := e.store.GetRatingsInDirectory(targets[name])
				require.NoError(t, err)
				assert.Equal(t, i%5+1, ratings[photo], name)
				selections, err := e.store.GetSelections(targets[name])
				require.NoError(t, err)
				assert.Equal(t, map[string]bool{photo: true}, selections, name)
				assert.Equal(t, map[string]string{"p.jpg": name}, tree(t, targets[name]))
			}
		})
	}
}

func TestUntouched(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	write(t, filepath.Join(e.old, "loose.jpg"), "loose")
	write(t, filepath.Join(e.old, "gphoto2 staging", "s.jpg"), "staging")
	outside := filepath.Join(e.base, "outside")
	write(t, filepath.Join(outside, "o.jpg"), "outside")
	linked := os.Symlink(outside, filepath.Join(e.old, "linked")) == nil
	insideLink := linked && os.Symlink(outside, filepath.Join(source, "inside")) == nil

	res := runAll(t, e.copyOnly(e.mover()))
	require.Len(t, res.Moved, 1)
	assert.Equal(t, map[string]string{"loose.jpg": "loose", "gphoto2 staging/s.jpg": "staging"}, tree(t, e.old))
	assert.Equal(t, map[string]string{"o.jpg": "outside"}, tree(t, outside))
	assert.Equal(t, map[string]string{"a.jpg": "photo a"}, tree(t, res.Moved[0].To))
	if linked {
		_, err := os.Lstat(filepath.Join(e.old, "linked"))
		assert.NoError(t, err)
	}
	if insideLink {
		_, err := os.Lstat(filepath.Join(source, "inside"))
		assert.NoError(t, err, "a link stays in the source")
		assert.Len(t, res.Problems, 1)
		// Only the link is left, so there is nothing more to offer.
		waiting, err := e.mover().Waiting(e.to)
		require.NoError(t, err)
		assert.Empty(t, waiting)
		assert.Empty(t, runAll(t, e.copyOnly(e.mover())).Moved)
		assert.Empty(t, e.rows())
	}
}

func TestLinkedImportsFolderIsNotMoved(t *testing.T) {
	e := newEnv(t)
	real := filepath.Join(e.base, "elsewhere")
	write(t, filepath.Join(real, "phone", "a.jpg"), "photo a")
	require.NoError(t, os.Remove(e.old))
	if err := os.Symlink(real, e.old); err != nil {
		t.Skip("links are not permitted:", err)
	}
	assert.Empty(t, runAll(t, e.mover()).Moved)
	assert.Equal(t, map[string]string{"phone/a.jpg": "photo a"}, tree(t, real))
}

func TestOriginalsThatDifferStay(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"changed.jpg": "before", "gone.jpg": "copy gone", "same.jpg": "same"})
	m := e.copyOnly(e.mover())
	res, err := m.MoveByCopy(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, res.Moved, 1)
	target := res.Moved[0].To
	write(t, filepath.Join(source, "changed.jpg"), "after!") // same size and time
	require.NoError(t, os.Remove(filepath.Join(target, "gone.jpg")))
	write(t, filepath.Join(source, "added.jpg"), "added")

	res, err = m.ClearSources(context.Background())
	require.NoError(t, err)
	assert.Len(t, res.Problems, 1)
	assert.Equal(t, map[string]string{"changed.jpg": "after!", "gone.jpg": "copy gone", "added.jpg": "added"}, tree(t, source))
	assert.Empty(t, e.rows())
}

func TestSameFileIsNeverRemoved(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	m := e.copyOnly(e.mover())
	res, err := m.MoveByCopy(context.Background(), nil)
	require.NoError(t, err)
	copied := filepath.Join(res.Moved[0].To, "a.jpg")
	require.NoError(t, os.Remove(copied))
	if err := os.Link(filepath.Join(source, "a.jpg"), copied); err != nil {
		t.Skip("hard links are not supported:", err)
	}
	_, err = m.ClearSources(context.Background())
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(source, "a.jpg"))
}

// failing is a copy that is damaged or changed while it is written.
type failing struct {
	imports.CopyFile
	during func()
	damage bool
}

func (f *failing) Write(p []byte) (int, error) {
	if f.during != nil {
		f.during()
	}
	if f.damage {
		p = []byte(strings.ToUpper(string(p)))
	}
	return f.CopyFile.Write(p)
}

func TestCopyFailures(t *testing.T) {
	tests := []struct {
		name string
		set  func(e *env, m *imports.Mover, source string, cancel context.CancelFunc)
		want string // in the problem, "" for a cancellation
	}{
		{name: "too little space", want: "Not enough space", set: func(_ *env, m *imports.Mover, _ string, _ context.CancelFunc) {
			m.Replace(imports.Ops{FreeSpace: func(string) (uint64, error) { return 500<<20 - 1, nil }})
		}},
		{name: "corrupted copy", want: "differs", set: func(_ *env, m *imports.Mover, _ string, _ context.CancelFunc) {
			wrap(m, func(f *failing) { f.damage = true })
		}},
		{name: "source changed during the copy", want: "differs", set: func(e *env, m *imports.Mover, source string, _ context.CancelFunc) {
			wrap(m, func(f *failing) {
				f.during = func() { write(e.t, filepath.Join(source, "a.jpg"), "PHOTO A") }
			})
		}},
		{name: "file added during the copy", want: "differs", set: func(e *env, m *imports.Mover, source string, _ context.CancelFunc) {
			wrap(m, func(f *failing) {
				f.during = func() { write(e.t, filepath.Join(source, "new.jpg"), "new") }
			})
		}},
		{name: "cancel in the middle of a file", set: func(_ *env, m *imports.Mover, _ string, cancel context.CancelFunc) {
			wrap(m, func(f *failing) { f.during = cancel })
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			// Larger than one chunk, so that a copy can stop inside it.
			big := strings.Repeat("abcd", 600_000)
			source := e.addDevice("phone", map[string]string{"a.jpg": "photo a", "big.mov": big})
			require.NoError(t, e.store.SaveRating(actor(e.store), join(source, "a.jpg"), 2))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			m := e.copyOnly(e.mover())
			tt.set(e, m, source, cancel)

			res, err := m.MoveByCopy(ctx, nil)
			if tt.want == "" {
				assert.ErrorIs(t, err, context.Canceled)
				assert.Empty(t, res.Problems)
			} else {
				require.NoError(t, err)
				require.Len(t, res.Problems, 1)
				assert.Contains(t, res.Problems[0], tt.want)
			}
			assert.Empty(t, res.Moved)
			e.noHidden()
			assert.Empty(t, e.rows())
			assert.Equal(t, big, tree(t, source)["big.mov"])
			ratings, err := e.store.GetRatingsInDirectory(source)
			require.NoError(t, err)
			assert.Len(t, ratings, 1)
		})
	}
}

func wrap(m *imports.Mover, set func(*failing)) {
	var previous imports.Ops
	previous = m.Replace(imports.Ops{Create: func(path string) (imports.CopyFile, error) {
		f, err := previous.Create(path)
		if err != nil {
			return nil, err
		}
		file := &failing{CopyFile: f}
		set(file)
		return file, nil
	}})
}

func TestOneFailureDoesNotStopTheOthers(t *testing.T) {
	e := newEnv(t)
	e.addDevice("one", map[string]string{"a.jpg": "a"})
	e.addDevice("two", map[string]string{"b.jpg": "b"})
	m := e.mover()
	m.BeforeMove = func(dir string) error {
		if filepath.Base(dir) == "one" {
			return errors.New("busy")
		}
		return nil
	}
	res, err := m.MoveByRename(context.Background())
	require.NoError(t, err)
	assert.Len(t, res.Problems, 1)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, "two", filepath.Base(res.Moved[0].To))
	assert.DirExists(t, filepath.Join(e.old, "one"))
}

type brokenCommit struct{ *storage.SQLiteStore }

func (brokenCommit) Commit(int64) error { return errors.New("disk full") }

func TestCommitFailure(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "a"})
	m := e.mover()
	m.Journal = brokenCommit{e.store}
	res, err := m.MoveByRename(context.Background())
	require.NoError(t, err)
	assert.Len(t, res.Problems, 1)
	assert.Equal(t, map[string]string{"a.jpg": "a"}, tree(t, source), "renamed back")

	e.copyOnly(m)
	_, err = m.MoveByCopy(context.Background(), nil)
	require.NoError(t, err)
	rows := e.rows()
	require.Len(t, rows, 1)
	assert.Equal(t, imports.StateCopied, rows[0].State)
	assert.FileExists(t, filepath.Join(source, "a.jpg"))

	res = runAll(t, e.mover())
	assert.Len(t, res.Moved, 1)
	assert.NoDirExists(t, source)
}

// TestResume covers each saved state with what can be on the disk.
func TestResume(t *testing.T) {
	const s, tg, h = "source", "target", "hidden"
	tests := []struct {
		name  string
		state imports.State
		disk  []string
		want  string            // folder below the imports folder that ends up with the photo, "" for none
		kept  map[string]string // folders below the imports folder that stay as they are
	}{
		{name: "planned, source only", state: imports.StatePlanned, disk: []string{s}, want: "phone"},
		{name: "planned, source and stale hidden", state: imports.StatePlanned, disk: []string{s, h}, want: "phone"},
		{name: "planned, target only", state: imports.StatePlanned, disk: []string{tg}, want: "phone"},
		{name: "planned, source and target", state: imports.StatePlanned, disk: []string{s, tg}, want: "phone (2)", kept: map[string]string{"phone": "foreign"}},
		{name: "planned, neither", state: imports.StatePlanned},
		{name: "copied, hidden and no target", state: imports.StateCopied, disk: []string{s, h}, want: "phone"},
		{name: "copied, hidden and target", state: imports.StateCopied, disk: []string{s, h, tg}, want: "phone (2)", kept: map[string]string{"phone": "foreign"}},
		{name: "copied, target and no hidden", state: imports.StateCopied, disk: []string{s, tg}, want: "phone"},
		{name: "copied, source only", state: imports.StateCopied, disk: []string{s}, want: "phone"},
		{name: "recorded", state: imports.StateRecorded, disk: []string{s, tg}, want: "phone"},
		{name: "recorded, source gone", state: imports.StateRecorded, disk: []string{tg}, want: "phone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			require.NoError(t, os.MkdirAll(e.to, 0o755))
			source, target := filepath.Join(e.old, "phone"), filepath.Join(e.to, "phone")
			require.NoError(t, e.store.SaveRating(actor(e.store), join(source, "a.jpg"), 4))
			id, err := e.store.Plan(source, target)
			require.NoError(t, err)
			switch tt.state {
			case imports.StateCopied:
				require.NoError(t, e.store.MarkCopied(id))
			case imports.StateRecorded:
				require.NoError(t, e.store.Commit(id))
			}
			hidden := filepath.Join(e.to, imports.HiddenPrefix+"1")
			require.Equal(t, int64(1), id)
			// A target next to an unfinished move is something else's, unless the
			// state says that the move made it.
			foreign := slices.Contains(tt.disk, h) || (tt.state == imports.StatePlanned && slices.Contains(tt.disk, s))
			for _, what := range tt.disk {
				switch {
				case what == s:
					write(t, join(source, "a.jpg"), "photo a")
				case what == h:
					write(t, join(hidden, "a.jpg"), "photo a")
				case foreign:
					write(t, join(target, "a.jpg"), "foreign")
				default:
					write(t, join(target, "a.jpg"), "photo a")
				}
			}

			res := runAll(t, e.mover())
			assert.Empty(t, res.Problems)
			assert.Empty(t, e.rows())
			e.noHidden()
			assert.NoDirExists(t, source)
			for name, content := range tt.kept {
				assert.Equal(t, content, tree(t, filepath.Join(e.to, name))["a.jpg"])
			}
			ratings, err := e.store.GetRatingsInDirectory(e.to)
			require.NoError(t, err)
			switch {
			case tt.want != "":
				assert.Equal(t, "photo a", tree(t, filepath.Join(e.to, tt.want))["a.jpg"])
				assert.Equal(t, map[string]int{join(e.to, tt.want+"/a.jpg"): 4}, ratings)
			default:
				assert.Empty(t, ratings, "no paths change")
				kept, err := e.store.GetRatingsInDirectory(source)
				require.NoError(t, err)
				assert.Len(t, kept, 1)
			}
		})
	}
}

func TestStaleCopyWithMoreThanTheSourceIsKept(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	id, err := e.store.Plan(source, filepath.Join(e.to, "phone"))
	require.NoError(t, err)
	require.Equal(t, int64(1), id)
	hidden := filepath.Join(e.to, imports.HiddenPrefix+"1")
	write(t, filepath.Join(hidden, "emptied.jpg"), "the source has lost this")

	res := runAll(t, e.copyOnly(e.mover()))
	assert.Len(t, res.Problems, 1)
	assert.FileExists(t, filepath.Join(hidden, "emptied.jpg"))
	require.Len(t, res.Moved, 1)
	assert.Empty(t, e.rows())
}

func TestStaleCopyWithALinkIsKept(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	_, err := e.store.Plan(source, filepath.Join(e.to, "phone"))
	require.NoError(t, err)
	hidden := filepath.Join(e.to, imports.HiddenPrefix+"1")
	write(t, filepath.Join(hidden, "a.jpg"), "photo a")
	if err := os.Symlink(source, filepath.Join(hidden, "unknown")); err != nil {
		t.Skipf("cannot create links here: %v", err)
	}

	res := runAll(t, e.copyOnly(e.mover()))
	assert.Len(t, res.Problems, 1)
	assert.FileExists(t, filepath.Join(hidden, "a.jpg"))
	require.Len(t, res.Moved, 1)
	assert.Empty(t, e.rows())
}

// The ratings of a folder that is gone must not go to the photos that move in.
func TestNameWithSavedRatingsIsNotUsed(t *testing.T) {
	e := newEnv(t)
	e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	require.NoError(t, e.store.SaveRating(actor(e.store), join(e.to, "phone/a.jpg"), 5))

	res := runAll(t, e.mover())
	require.Len(t, res.Moved, 1)
	assert.Equal(t, filepath.Join(e.to, "phone (2)"), res.Moved[0].To)
	ratings, err := e.store.GetRatingsInDirectory(res.Moved[0].To)
	require.NoError(t, err)
	assert.Empty(t, ratings)
}

func TestIsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.jpg")
	write(t, file, "photo")
	assert.True(t, imports.IsFile(file, 0o644))
	assert.True(t, imports.IsFile(file, fs.ModeIrregular|0o666), "a file that is only online")
	assert.False(t, imports.IsFile(dir, fs.ModeDir|0o755))
	assert.False(t, imports.IsFile(dir, fs.ModeDir|fs.ModeIrregular))
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("cannot create links here: %v", err)
	}
	assert.False(t, imports.IsFile(link, fs.ModeSymlink))
	assert.False(t, imports.IsFile(link, fs.ModeIrregular), "a junction")
}

func TestChosenFolderMissingOrChanged(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	first := filepath.Join(e.base, "first")
	_, err := e.store.Plan(source, filepath.Join(first, "phone"))
	require.NoError(t, err)

	m := e.mover()
	m.Root = func() (string, error) { return "", errors.New("not available") }
	for _, move := range []func() (imports.Result, error){
		func() (imports.Result, error) { return m.MoveByRename(context.Background()) },
		func() (imports.Result, error) { return m.MoveByCopy(context.Background(), nil) },
	} {
		_, err := move()
		assert.ErrorContains(t, err, "not available")
	}
	assert.Equal(t, filepath.Join(first, "phone"), e.rows()[0].TargetDir)
	assert.FileExists(t, filepath.Join(source, "a.jpg"))
	assert.NoDirExists(t, e.to)

	// Planned, only the source: the move is planned again in the current folder.
	res := runAll(t, e.mover())
	require.Len(t, res.Moved, 1)
	assert.Equal(t, filepath.Join(e.to, "phone"), res.Moved[0].To)
	assert.NoDirExists(t, first)
}

func TestUnavailableTargetKeepsTheRow(t *testing.T) {
	for _, state := range []imports.State{imports.StatePlanned, imports.StateCopied, imports.StateRecorded} {
		t.Run(string(state), func(t *testing.T) {
			e := newEnv(t)
			source := filepath.Join(e.old, "phone")
			if state != imports.StatePlanned {
				write(t, join(source, "a.jpg"), "photo a")
			}
			id, err := e.store.Plan(source, filepath.Join(e.base, "unplugged", "phone"))
			require.NoError(t, err)
			switch state {
			case imports.StateCopied:
				require.NoError(t, e.store.MarkCopied(id))
			case imports.StateRecorded:
				require.NoError(t, e.store.Commit(id))
			}
			res := runAll(t, e.mover())
			assert.NotEmpty(t, res.Problems)
			assert.Empty(t, res.Moved)
			require.Len(t, e.rows(), 1)
			assert.Equal(t, state, e.rows()[0].State)
			if state != imports.StatePlanned {
				assert.FileExists(t, join(source, "a.jpg"))
			}
		})
	}
}

func TestTwoMoversAtOnce(t *testing.T) {
	e := newEnv(t)
	e.addDevice("phone", map[string]string{"a.jpg": "a"})
	first, second := e.mover(), e.mover()
	first.BeforeMove = func(string) error {
		_, err := second.MoveByRename(context.Background())
		assert.ErrorIs(t, err, imports.ErrBusy)
		_, err = second.MoveByCopy(context.Background(), nil)
		assert.ErrorIs(t, err, imports.ErrBusy)
		_, err = second.ClearSources(context.Background())
		assert.ErrorIs(t, err, imports.ErrBusy)
		return nil
	}
	res, err := first.MoveByRename(context.Background())
	require.NoError(t, err)
	assert.Len(t, res.Moved, 1)
	_, err = second.MoveByRename(context.Background())
	assert.NoError(t, err, "the lock is released")
}
