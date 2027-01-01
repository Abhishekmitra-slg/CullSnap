package moves

import (
	"bytes"
	"context"
	"cullsnap/internal/heic"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func noProgress(_, _ int, _ string) {}

// newDuplicatesFolder creates three identical throwaway photos.
func newDuplicatesFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 90, 255})
		}
	}
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		f, err := os.Create(filepath.Join(dir, name))
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, img, nil))
		require.NoError(t, f.Close())
	}
	return dir
}

// snapshot maps every file below dir to its content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	require.NoError(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	}))
	return files
}

func proposedPaths(res *DedupeResult) []string {
	var paths []string
	for g := range res.DuplicateGroups {
		duplicates := res.DuplicateGroups[g].Duplicates
		for i := range duplicates {
			for j := range duplicates[i].Files {
				paths = append(paths, duplicates[i].Files[j].Path)
			}
			paths = append(paths, duplicates[i].Sidecars...)
		}
	}
	return paths
}

func newDuplicatesApp(t *testing.T) (a *App, store *storage.SQLiteStore) {
	t.Helper()
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return NewApp(store), store
}

func TestDuplicates_ScanConfirmRerunUndo(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	ctx := context.Background()
	before := snapshot(t, dir)

	// Scanning only proposes moves.
	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	require.Len(t, paths, 2)
	require.Equal(t, before, snapshot(t, dir), "a scan must not touch files")

	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Len(t, moved.Moved, 2)
	require.Empty(t, moved.Errors)
	afterMove := snapshot(t, dir)
	require.NotEqual(t, before, afterMove)

	// A re-run proposes nothing.
	res, err = a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Empty(t, res.DuplicateGroups)
	require.Equal(t, afterMove, snapshot(t, dir))

	// A new App stands in for a restart.
	restarted := NewApp(store)
	status, err := restarted.CheckDedupStatus(dir)
	require.NoError(t, err)
	require.Equal(t, 2, status.UndoCount)

	undone, err := restarted.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 2, undone.Restored)
	require.Empty(t, undone.Errors)
	require.Equal(t, before, snapshot(t, dir), "undo must restore the folder exactly")

	status, err = restarted.CheckDedupStatus(dir)
	require.NoError(t, err)
	require.Zero(t, status.UndoCount)
}

func TestMoveDuplicates_RejectsPathsOutsideTheScan(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	before := snapshot(t, dir)

	_, err := a.moveDuplicates(context.Background(), dir, []string{filepath.Join(dir, "a.jpg")}, noProgress)
	require.Error(t, err, "no scan has run")

	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	_, err = a.moveDuplicates(context.Background(), dir, []string{res.DuplicateGroups[0].Keep.Files[0].Path}, noProgress)
	require.ErrorContains(t, err, "meant to stay", "the kept photo was not proposed")
	_, err = a.moveDuplicates(context.Background(), dir, []string{filepath.Join(dir, "elsewhere.jpg")}, noProgress)
	require.ErrorContains(t, err, "in no group")
	require.Equal(t, before, snapshot(t, dir))
}

func TestUndoDuplicateMove_KeepsNewFileWithOriginalName(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	ctx := context.Background()
	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	_, err = a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(paths[0], []byte("newer"), 0o644))

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 2, undone.Restored)
	require.Len(t, undone.Renamed, 1)
	files := snapshot(t, dir)
	require.Equal(t, "newer", files[paths[0]])
	require.Len(t, files, 4)
}

func TestUndoDuplicateMove_MissingAndUnfinishedMoves(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := t.TempDir()
	dupes := filepath.Join(dir, "duplicates")
	require.NoError(t, os.Mkdir(dupes, 0o755))
	original := filepath.Join(dir, "a.jpg")
	partial := filepath.Join(dupes, "a.jpg")
	require.NoError(t, os.WriteFile(original, []byte("full"), 0o644))
	require.NoError(t, os.WriteFile(partial, nil, 0o644))

	_, err := store.RecordDuplicateMove(actor(store), 1, dir, original, partial, 4)
	require.NoError(t, err)
	_, err = store.RecordDuplicateMove(actor(store), 1, dir, filepath.Join(dir, "gone.jpg"), filepath.Join(dupes, "gone.jpg"), 4)
	require.NoError(t, err)
	unplugged := filepath.Join(dir, "unplugged", "b.jpg")
	_, err = store.RecordDuplicateMove(actor(store), 1, dir, unplugged, filepath.Join(dir, "unplugged", "duplicates", "b.jpg"), 4)
	require.NoError(t, err)

	undone, err := a.undoDuplicateMove(context.Background(), dir, noProgress)
	require.NoError(t, err)
	require.Zero(t, undone.Restored)
	require.Len(t, undone.Missing, 1)
	require.Len(t, undone.Errors, 1)
	require.Equal(t, "full", snapshot(t, dir)[original])

	left, err := store.GetLastDuplicateMoves(dir)
	require.NoError(t, err)
	require.Len(t, left, 1, "an unreachable folder must stay undoable")
	require.Equal(t, unplugged, left[0].OriginalPath)
}

func TestStartDedupeRun_IsExclusive(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	_, finish, err := a.locks.StartRun(context.Background())
	require.NoError(t, err)
	_, _, err = a.locks.StartRun(context.Background())
	require.Error(t, err)
	finish()
	_, finish, err = a.locks.StartRun(context.Background())
	require.NoError(t, err)
	finish()
}

// A user can link the duplicates folder to another drive. Undo must not delete the
// link after the first photo, because the others would then look missing.
func TestUndoDuplicateMove_KeepsLinkedDuplicatesFolder(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	link := filepath.Join(dir, "duplicates")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	ctx := context.Background()
	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	_, err = a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 2, undone.Restored)
	require.Empty(t, undone.Missing)
	for _, path := range paths {
		require.FileExists(t, path)
	}
	info, err := os.Lstat(link)
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&os.ModeSymlink)
}

func TestFindDuplicates_CountsPhotosItCannotCompare(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "damaged.jpg"), []byte("not a photo"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "clip.mp4"), []byte("video"), 0o600))

	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	require.Len(t, res.DuplicateGroups, 1)
	require.Equal(t, 1, res.NotCompared)
}

// Only a HEIC that cannot be read counts as not compared, not HEIC files in general.
func TestFindDuplicates_ComparesReadableHEIC(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = cache
	dir := newDuplicatesFolder(t)

	// The thumbnail is already there, so that the test needs no HEIC decoder.
	readable := filepath.Join(dir, "photo.heic")
	content, err := os.ReadFile(filepath.Join("..", "heic", "testdata", "tiles.heic"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(readable, content, 0o600))
	info, err := os.Stat(readable)
	require.NoError(t, err)
	var thumb bytes.Buffer
	require.NoError(t, jpeg.Encode(&thumb, image.NewGray(image.Rect(0, 0, 300, 222)), nil))
	thumbPath := filepath.Join(cache.CacheDir(), heic.CacheKey(readable, info.ModTime())+".jpg")
	require.NoError(t, os.WriteFile(thumbPath, thumb.Bytes(), 0o600))

	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	require.Zero(t, res.NotCompared)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "damaged.heic"), []byte("not a photo"), 0o600))
	res, err = a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	require.Equal(t, 1, res.NotCompared)
}

// An export holds the files while it copies; a move in between would split a shot.
func TestDuplicateMovesWaitForAnExport(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newDuplicatesFolder(t)
	res, err := a.FindDuplicates(dir, 8)
	require.NoError(t, err)
	paths := proposedPaths(res)

	waits := func(operation func() error) {
		t.Helper()
		a.locks.Files.Lock()
		before := snapshot(t, dir)
		done := make(chan error, 1)
		go func() { done <- operation() }()
		select {
		case <-done:
			t.Error("did not wait for the files to be free")
		case <-time.After(200 * time.Millisecond):
		}
		require.Equal(t, before, snapshot(t, dir))
		a.locks.Files.Unlock()
		require.NoError(t, <-done)
	}
	waits(func() error { _, err := a.MoveDuplicates(dir, paths); return err })
	waits(func() error { _, err := a.UndoDuplicateMove(dir); return err })
}
