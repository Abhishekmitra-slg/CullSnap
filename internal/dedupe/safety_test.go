package dedupe

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/corona10/goimagehash"
)

// writeFile creates a throwaway file with known content.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertContent fails unless path holds exactly want.
func assertContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}

// moveOne moves a photo that has a single file.
func moveOne(src string, journal MoveJournal) (string, error) {
	return onlyPath(MoveDuplicate([]string{src}, journal))
}

// moveTo moves a file to a chosen path.
func moveTo(src, wanted string) (string, error) {
	return onlyPath(moveTogether([]Move{{OriginalPath: src, MovedPath: wanted}}, nil, false))
}

// restoreOne restores a photo that has a single file.
func restoreOne(moved, original string) (string, error) {
	restored, err := RestoreDuplicate([]Move{{OriginalPath: original, MovedPath: moved}}, nil)
	if err != nil {
		return "", err
	}
	return restored[0].OriginalPath, nil
}

func onlyPath(moves []Move, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return moves[0].MovedPath, nil
}

func TestMoveDuplicate_NeverOverwritesExistingFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	existing := filepath.Join(dir, "duplicates", "photo.jpg")
	writeFile(t, src, "new")
	writeFile(t, existing, "old")

	newPath, err := moveOne(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, existing, "old")
	assertContent(t, newPath, "new")
}

func TestFindDuplicates_RerunMovesNothing(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg", filepath.Join("sub", "d.jpg")} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := createTestImage(path, 100, 100, color.RGBA{255, 0, 0, 255}); err != nil {
			t.Fatal(err)
		}
	}

	run := func() {
		t.Helper()
		groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		groups, err = SelectKeepers(context.Background(), groups, 8, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var photos [][]string
		for _, g := range groups {
			for _, p := range g.Photos {
				if !p.IsUnique {
					photos = append(photos, p.Files())
				}
			}
		}
		if _, errs := MoveDuplicates(context.Background(), photos, nil, nil); len(errs) > 0 {
			t.Fatal(errs)
		}
	}

	run()
	first := listFiles(t, dir)
	run()
	second := listFiles(t, dir)
	if len(first) != 4 || len(second) != 4 {
		t.Fatalf("lost files: first=%v second=%v", first, second)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Errorf("re-run moved files:\nfirst  %v\nsecond %v", first, second)
			break
		}
	}
}

// listFiles returns every regular file below dir, in lexical order.
func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestFindDuplicates_SkipsDuplicatesFolderInAnyCase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Duplicates", "a.jpg")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createTestImage(path, 100, 100, color.RGBA{255, 0, 0, 255}); err != nil {
		t.Fatal(err)
	}
	groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Errorf("expected the folder to be skipped, got %d groups", len(groups))
	}
}

// Photo b is close to both a and c, but a and c are far apart. FindDuplicates
// alone keeps b and c, so a second run would move one of them.
func TestSelectKeepers_NoTwoKeptPhotosAreSimilar(t *testing.T) {
	dir := t.TempDir()
	photo := func(name string, hash uint64, size int) *PhotoInfo {
		path := filepath.Join(dir, name)
		if err := createTestImage(path, size, size, color.RGBA{255, 0, 0, 255}); err != nil {
			t.Fatal(err)
		}
		return &PhotoInfo{Path: path, Hash: goimagehash.NewImageHash(hash, goimagehash.DHash)}
	}
	a, b, c := photo("a.jpg", 0, 100), photo("b.jpg", 0x1F, 100), photo("c.jpg", 0x3FF, 100)
	far := photo("far.jpg", 0xFFFFFFFF00000000, 100)
	groups := []*DuplicateGroup{{Photos: []*PhotoInfo{a, b}}, {Photos: []*PhotoInfo{c}}, {Photos: []*PhotoInfo{far}}}
	// The AI score makes b the kept photo of the first group.
	aiScore := func(path string) (float64, bool) { return map[string]float64{b.Path: 1}[path], true }

	groups, err := SelectKeepers(context.Background(), groups, 8, "", nil, aiScore)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || len(groups[0].Photos) != 3 || len(groups[1].Photos) != 1 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	if a.IsUnique || !b.IsUnique || c.IsUnique || !far.IsUnique {
		t.Errorf("kept a=%v b=%v c=%v far=%v, want only b and far", a.IsUnique, b.IsUnique, c.IsUnique, far.IsUnique)
	}
}

func TestMoveDuplicate_NumbersEveryCollision(t *testing.T) {
	dir := t.TempDir()
	for i, want := range []string{"photo.jpg", "photo_1.jpg", "photo_2.jpg"} {
		src := filepath.Join(dir, "photo.jpg")
		writeFile(t, src, fmt.Sprint(i))
		got, err := moveOne(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(got) != want {
			t.Errorf("move %d went to %s, want %s", i, got, want)
		}
		assertContent(t, got, fmt.Sprint(i))
	}
}

func TestMoveDuplicate_ConcurrentMovesKeepEveryFile(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "out", "photo.jpg")
	writeFile(t, filepath.Join(dir, "out", "keep.txt"), "")
	const count = 32
	var wg sync.WaitGroup
	for i := range count {
		src := filepath.Join(dir, fmt.Sprint(i), "photo.jpg")
		writeFile(t, src, fmt.Sprint(i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := moveTo(src, dst); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	seen := make(map[string]bool)
	for _, path := range listFiles(t, filepath.Join(dir, "out")) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		seen[string(data)] = true
	}
	if len(seen) != count+1 { // the extra entry is keep.txt
		t.Errorf("found %d distinct files, want %d", len(seen), count+1)
	}
}

func TestMoveDuplicate_RefusesFileAlreadyInDuplicates(t *testing.T) {
	src := filepath.Join(t.TempDir(), "duplicates", "photo.jpg")
	writeFile(t, src, "x")
	if _, err := moveOne(src, nil); err == nil {
		t.Error("expected an error")
	}
	assertContent(t, src, "x")
}

type fakeJournal struct {
	recordErr error
	records   map[int64]string
}

func (j *fakeJournal) RecordMove(_, movedPath string, _ int64) (int64, error) {
	if j.recordErr != nil {
		return 0, j.recordErr
	}
	id := int64(len(j.records) + 1)
	j.records[id] = movedPath
	return id, nil
}

func (j *fakeJournal) ForgetMove(id int64) error {
	delete(j.records, id)
	return nil
}

func TestMoveDuplicate_StaysPutWhenMoveCannotBeRecorded(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "x")
	if _, err := moveOne(src, &fakeJournal{recordErr: errors.New("disk full")}); err == nil {
		t.Fatal("expected an error")
	}
	if files := listFiles(t, dir); len(files) != 1 || files[0] != src {
		t.Errorf("unexpected files: %v", files)
	}
}

func TestMoveDuplicates_ReportsCompletedMovesWhenCancelled(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")}
	for _, path := range paths {
		writeFile(t, path, path)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	journal := &fakeJournal{records: map[int64]string{}}
	moves, errs := MoveDuplicates(ctx, [][]string{{paths[0]}, {paths[1]}}, journal, func(_, _ int, _ string) { cancel() })
	if len(moves) != 1 || moves[0].OriginalPath != paths[0] {
		t.Errorf("unexpected moves: %v", moves)
	}
	if len(errs) != 1 || !errors.Is(errs[0], context.Canceled) {
		t.Errorf("unexpected errors: %v", errs)
	}
	assertContent(t, paths[1], paths[1])
	if len(journal.records) != 1 {
		t.Errorf("expected 1 record, got %v", journal.records)
	}
}

func TestMoveDuplicates_ContinuesAfterFailure(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.jpg")
	writeFile(t, good, "x")
	moves, errs := MoveDuplicates(context.Background(), [][]string{{filepath.Join(dir, "missing.jpg")}, {good}}, nil, nil)
	if len(moves) != 1 || len(errs) != 1 {
		t.Errorf("moves=%v errs=%v", moves, errs)
	}
}

func TestRestoreDuplicate(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "moved")
	moved, err := moveOne(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreOne(moved, src)
	if err != nil {
		t.Fatal(err)
	}
	if restored != src {
		t.Errorf("restored to %s, want %s", restored, src)
	}
	assertContent(t, src, "moved")
	if _, err := os.Stat(filepath.Dir(moved)); !os.IsNotExist(err) {
		t.Errorf("expected the empty duplicates folder to be removed, got %v", err)
	}
}

func TestRestoreDuplicate_NeverOverwritesNewFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "moved")
	moved, err := moveOne(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, src, "newer")
	restored, err := restoreOne(moved, src)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, src, "newer")
	assertContent(t, restored, "moved")
}

// Moving between file systems cannot use rename, so this covers the copy fallback.
func TestMoveWithoutReplacing_AcrossFileSystems(t *testing.T) {
	otherFS, err := os.MkdirTemp("/dev/shm", "cullsnap-test-")
	if err != nil {
		t.Skip("no second file system available")
	}
	defer func() { _ = os.RemoveAll(otherFS) }()
	src := filepath.Join(otherFS, "photo.jpg")
	wanted := filepath.Join(t.TempDir(), "photo.jpg")
	writeFile(t, src, "new")
	writeFile(t, wanted, "old")
	before, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}

	got, err := moveTo(src, wanted)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, wanted, "old")
	assertContent(t, got, "new")
	after, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("modification time changed from %v to %v", before.ModTime(), after.ModTime())
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("expected the source to be gone, got %v", err)
	}
}

// Network drives can report an error for a rename or delete that did happen.
// The file at the new location is then the only copy and must survive.
func TestMove_KeepsOnlyCopyWhenFileSystemReportsFalseError(t *testing.T) {
	errFalse := errors.New("network reported an error")
	falseError := func(operation func() error) error {
		if err := operation(); err != nil {
			return err
		}
		return errFalse
	}
	tests := []struct {
		name   string
		rename func(src, dst string) error
		remove func(path string) error
	}{
		{
			name:   "rename succeeded",
			rename: func(src, dst string) error { return falseError(func() error { return os.Rename(src, dst) }) },
			remove: os.Remove,
		},
		{
			name:   "delete after copy succeeded",
			rename: func(_, _ string) error { return errors.New("cross-device link") },
			remove: func(path string) error { return falseError(func() error { return os.Remove(path) }) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			renameFile, removeSource = tt.rename, tt.remove
			t.Cleanup(func() { renameFile, removeSource = os.Rename, os.Remove })
			dir := t.TempDir()
			src := filepath.Join(dir, "photo.jpg")
			writeFile(t, src, "only copy")
			journal := &fakeJournal{records: map[int64]string{}}

			moved, err := moveOne(src, journal)
			if err != nil {
				t.Fatal(err)
			}
			assertContent(t, moved, "only copy")
			if len(journal.records) != 1 {
				t.Errorf("expected the move to stay undoable, got %v", journal.records)
			}

			restored, err := restoreOne(moved, src)
			if err != nil {
				t.Fatal(err)
			}
			assertContent(t, restored, "only copy")
		})
	}
}

// If the source vanishes before anything was copied, only our own reservation is
// left. It holds no photo data and must not be reported as a moved photo.
func TestMove_CleansUpReservationWhenSourceVanishes(t *testing.T) {
	renameFile = func(src, _ string) error { return errors.Join(os.Remove(src), errors.New("rename failed")) }
	t.Cleanup(func() { renameFile = os.Rename })
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "x")
	journal := &fakeJournal{records: map[int64]string{}}
	moves, err := MoveDuplicate([]string{src}, journal)
	if err == nil {
		t.Fatal("expected an error")
	}
	if len(moves) != 0 || len(listFiles(t, dir)) != 0 || len(journal.records) != 0 {
		t.Errorf("moves=%v files=%v records=%v", moves, listFiles(t, dir), journal.records)
	}
}

// If the new file could be the last copy but does not look right, it is kept,
// reported and stays undoable.
func TestMove_KeepsAndReportsUnclearCopyWhenSourceVanishes(t *testing.T) {
	renameFile = func(src, dst string) error {
		return errors.Join(os.Remove(src), os.WriteFile(dst, []byte("unexpected size"), 0o644), errors.New("rename failed"))
	}
	t.Cleanup(func() { renameFile = os.Rename })
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "x")
	journal := &fakeJournal{records: map[int64]string{}}
	moves, err := MoveDuplicate([]string{src}, journal)
	if err == nil {
		t.Fatal("expected an error")
	}
	if len(moves) != 1 || moves[0].OriginalPath != src || len(journal.records) != 1 {
		t.Fatalf("moves=%v records=%v", moves, journal.records)
	}
	assertContent(t, moves[0].MovedPath, "unexpected size")
}

// interferingJournal lets another program write to the target after it was reserved.
type interferingJournal struct {
	fakeJournal
	t *testing.T
}

func (j *interferingJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	writeFile(j.t, movedPath, "other program")
	return j.fakeJournal.RecordMove(originalPath, movedPath, size)
}

// A file that another program puts at a reserved name is not ours to replace or
// delete, no matter when it appears.
func TestMoveDuplicate_LeavesFileOfAnotherProgramAlone(t *testing.T) {
	errCrossDevice := errors.New("cross-device link")
	overwrite := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, "other program")
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, dst string)
		early bool
	}{
		{name: "before the move", early: true},
		{name: "while copying to another drive", setup: func(t *testing.T, dst string) {
			renameFile = func(_, _ string) error {
				overwrite(t, dst)
				return errCrossDevice
			}
		}},
		{name: "after copying to another drive", setup: func(t *testing.T, dst string) {
			renameFile = func(_, _ string) error { return errCrossDevice }
			removeSource = func(_ string) error {
				overwrite(t, dst)
				return errors.New("permission denied")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(func() { renameFile, removeSource = os.Rename, os.Remove })
			dir := t.TempDir()
			src := filepath.Join(dir, "photo.jpg")
			dst := filepath.Join(dir, "duplicates", "photo.jpg")
			writeFile(t, src, "photo")
			if tt.setup != nil {
				tt.setup(t, dst)
			}
			records := &fakeJournal{records: map[int64]string{}}
			var journal MoveJournal = records
			if tt.early {
				journal = &interferingJournal{fakeJournal: *records, t: t}
			}

			moves, err := MoveDuplicate([]string{src}, journal)
			if err == nil {
				t.Fatal("expected an error")
			}
			if len(moves) != 0 || len(records.records) != 0 {
				t.Errorf("moves=%v records=%v", moves, records.records)
			}
			assertContent(t, src, "photo")
			assertContent(t, dst, "other program")
			if files := listFiles(t, dir); len(files) != 2 {
				t.Errorf("unexpected files: %v", files)
			}
		})
	}
}

func TestSweepTemporaryCopies(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * staleCopyAge)
	leftover := fmt.Sprintf(".cullsnap-%d-1.tmp", old.Unix())
	// A copy gets the modification time of its photo, so that says nothing about its age.
	running := fmt.Sprintf(".cullsnap-%d-1.tmp", time.Now().Unix())
	keep := []string{running, ".cullsnap-1.jpg", ".cullsnap-x-1.tmp", "photo.tmp", "photo.jpg"}
	for _, name := range append([]string{leftover}, keep...) {
		writeFile(t, filepath.Join(dir, name), name)
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}

	if err := SweepTemporaryCopies(dir); err != nil {
		t.Fatal(err)
	}
	if files := listFiles(t, dir); len(files) != len(keep) {
		t.Errorf("unexpected files: %v", files)
	}
	if _, err := os.Lstat(filepath.Join(dir, leftover)); !os.IsNotExist(err) {
		t.Errorf("expected the leftover to be gone, got %v", err)
	}
}

func TestMove_CleansUpWhenDeleteReallyFails(t *testing.T) {
	renameFile = func(_, _ string) error { return errors.New("cross-device link") }
	removeSource = func(_ string) error { return errors.New("permission denied") }
	t.Cleanup(func() { renameFile, removeSource = os.Rename, os.Remove })
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	writeFile(t, src, "x")
	journal := &fakeJournal{records: map[int64]string{}}
	if _, err := moveOne(src, journal); err == nil {
		t.Fatal("expected an error")
	}
	assertContent(t, src, "x")
	if len(listFiles(t, dir)) != 1 || len(journal.records) != 0 {
		t.Errorf("files=%v records=%v", listFiles(t, dir), journal.records)
	}
}
