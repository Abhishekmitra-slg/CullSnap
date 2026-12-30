package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// newPairFolder creates one RAW and JPEG pair per name. All of them show the same
// picture, so every file looks like a duplicate of every other file.
func newPairFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			img.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 2), 90, 255})
		}
	}
	var preview bytes.Buffer
	require.NoError(t, jpeg.Encode(&preview, img, nil))

	// The smallest RAF file: a header that points at an embedded JPEG preview.
	const headerSize = 92
	rawFile := make([]byte, headerSize, headerSize+preview.Len())
	copy(rawFile, "FUJIFILMCCD-RAW 0201")
	binary.BigEndian.PutUint32(rawFile[84:], headerSize)
	binary.BigEndian.PutUint32(rawFile[88:], uint32(preview.Len()))
	rawFile = append(rawFile, preview.Bytes()...)

	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".JPG"), preview.Bytes(), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".RAF"), rawFile, 0o644))
	}
	return dir
}

func TestFindDuplicates_PairIsNotItsOwnDuplicate(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1")
	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	require.Empty(t, res.DuplicateGroups, "a RAW and its JPEG are one photo")
	require.Len(t, res.UniquePhotos, 2)
}

func TestDuplicates_PairsStayTogetherThroughMoveRerunAndUndo(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2", "IMG_3")
	ctx := context.Background()
	before := snapshot(t, dir)

	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Len(t, res.DuplicateGroups, 1)
	group := res.DuplicateGroups[0]
	require.Len(t, group.Keep.Files, 2)
	require.Len(t, group.Duplicates, 2)
	paths := proposedPaths(res)
	require.Len(t, paths, 4)

	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	require.Len(t, moved.Moved, 4)
	for _, m := range moved.Moved {
		require.Equal(t, filepath.Join(dir, "duplicates", filepath.Base(m.OriginalPath)), m.MovedPath)
	}

	res, err = a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Empty(t, res.DuplicateGroups, "a re-run must propose nothing")

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 4, undone.Restored)
	require.Equal(t, before, snapshot(t, dir))
}

func TestMoveDuplicates_RejectsHalfAPair(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	before := snapshot(t, dir)
	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	require.Len(t, paths, 2)

	_, err = a.moveDuplicates(context.Background(), dir, paths[:1], noProgress)
	require.ErrorContains(t, err, "belongs together")
	require.Equal(t, before, snapshot(t, dir))
}

func TestUndoDuplicateMove_RestoresPairUnderOneName(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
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
	require.Len(t, undone.Renamed, 2)
	files := snapshot(t, dir)
	require.Equal(t, "newer", files[paths[0]])
	for _, path := range paths {
		ext := filepath.Ext(path)
		require.Contains(t, files, path[:len(path)-len(ext)]+"_1"+ext)
	}
	left, err := store.GetLastDuplicateMoves(dir)
	require.NoError(t, err)
	require.Empty(t, left)
}

func TestDuplicates_EditFilesFollowTheirPhoto(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	for _, name := range []string{"IMG_1.xmp", "IMG_1.RAF.xmp", "IMG_2.xmp", "IMG_2.RAF.xmp", "unrelated.xmp"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("edits of "+name), 0o644))
	}
	ctx := context.Background()
	before := snapshot(t, dir)

	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Len(t, res.DuplicateGroups, 1)
	require.Len(t, res.DuplicateGroups[0].Duplicates, 1)
	require.Len(t, res.DuplicateGroups[0].Duplicates[0].Sidecars, 2)
	paths := proposedPaths(res)
	require.Len(t, paths, 4)

	// Leaving the edits behind is not possible, even if the frontend asks for it.
	_, err = a.moveDuplicates(ctx, dir, paths[:2], noProgress)
	require.ErrorContains(t, err, "belongs together")
	require.Equal(t, before, snapshot(t, dir))

	_, err = a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Len(t, moved.Moved, 4)
	after := snapshot(t, dir)
	for _, path := range paths {
		require.NotContains(t, after, path)
		require.Equal(t, before[path], after[filepath.Join(dir, "duplicates", filepath.Base(path))])
	}
	require.Contains(t, after, filepath.Join(dir, "unrelated.xmp"))

	// A taken name renames the whole photo, edits included.
	require.NoError(t, os.WriteFile(paths[0], []byte("newer"), 0o644))
	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 4, undone.Restored)
	require.Len(t, undone.Renamed, 4)
	restored := snapshot(t, dir)
	stem := paths[0][:len(paths[0])-len(".JPG")]
	for _, ext := range []string{".JPG", ".RAF", ".xmp", ".RAF.xmp"} {
		require.Equal(t, before[stem+ext], restored[stem+"_1"+ext])
	}
}

// reservation is what a killed move leaves at a name that src was about to get.
// TestMove_CrashLeavesRecoverableState in the dedupe package checks that this is the
// state a crash really produces.
func reservation(src string) []byte {
	return []byte("CullSnap reserved this name for " + src + "\n")
}

func TestUndoDuplicateMove_AfterCrashDuringMove(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	ctx := context.Background()
	before := snapshot(t, dir)
	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	moved, err := a.moveDuplicates(ctx, dir, proposedPaths(res), noProgress)
	require.NoError(t, err)

	// The JPEG moved, but the crash came before the RAW did.
	rawMove := moved.Moved[1]
	require.NoError(t, os.Rename(rawMove.MovedPath, rawMove.OriginalPath))
	require.NoError(t, os.WriteFile(rawMove.MovedPath, reservation(rawMove.OriginalPath), 0o644))

	undone, err := NewApp(store).undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 1, undone.Restored)
	require.Empty(t, undone.Renamed)
	require.Empty(t, undone.Missing)
	require.Equal(t, before, snapshot(t, dir))
	require.NoDirExists(t, filepath.Join(dir, "duplicates"))
	left, err := store.GetLastDuplicateMoves(dir)
	require.NoError(t, err)
	require.Empty(t, left)
}

func TestUndoDuplicateMove_AfterCrashDuringUndo(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	ctx := context.Background()
	before := snapshot(t, dir)
	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	moved, err := a.moveDuplicates(ctx, dir, proposedPaths(res), noProgress)
	require.NoError(t, err)

	// The JPEG went back, but the crash came before the RAW did.
	jpegMove, rawMove := moved.Moved[0], moved.Moved[1]
	require.NoError(t, os.Rename(jpegMove.MovedPath, jpegMove.OriginalPath))
	require.NoError(t, os.WriteFile(rawMove.OriginalPath, reservation(rawMove.MovedPath), 0o644))

	undone, err := NewApp(store).undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 2, undone.Restored)
	require.Empty(t, undone.Renamed, "both files must get their original names")
	require.Empty(t, undone.Missing)
	require.Equal(t, before, snapshot(t, dir))
}

// If an original name is taken, an undo picks a numbered name for the whole pair. After
// a crash, the next undo must continue with that name and tidy up.
func TestUndoDuplicateMove_AfterCrashDuringNumberedUndo(t *testing.T) {
	tests := []struct {
		name  string
		crash func(t *testing.T, moved, target []string)
	}{
		{name: "before the first file", crash: func(t *testing.T, moved, target []string) {
			require.NoError(t, os.WriteFile(target[0], reservation(moved[0]), 0o644))
			require.NoError(t, os.WriteFile(target[1], reservation(moved[1]), 0o644))
		}},
		{name: "between the files", crash: func(t *testing.T, moved, target []string) {
			require.NoError(t, os.Rename(moved[0], target[0]))
			require.NoError(t, os.WriteFile(target[1], reservation(moved[1]), 0o644))
		}},
		{name: "before the records were dropped", crash: func(t *testing.T, moved, target []string) {
			require.NoError(t, os.Rename(moved[0], target[0]))
			require.NoError(t, os.Rename(moved[1], target[1]))
		}},
		{name: "while moving the first file back again", crash: func(t *testing.T, moved, target []string) {
			require.NoError(t, os.Rename(moved[0], target[0]))
			require.NoError(t, os.WriteFile(moved[0], reservation(target[0]), 0o644))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, store := newDuplicatesApp(t)
			dir := newPairFolder(t, "IMG_1", "IMG_2")
			ctx := context.Background()
			res, err := a.findDuplicates(ctx, dir, 8, noProgress)
			require.NoError(t, err)
			_, err = a.moveDuplicates(ctx, dir, proposedPaths(res), noProgress)
			require.NoError(t, err)
			records, err := store.GetLastDuplicateMoves(dir)
			require.NoError(t, err)
			require.Len(t, records, 2)

			want := snapshot(t, dir)
			var moved, target []string
			for _, r := range records {
				ext := filepath.Ext(r.OriginalPath)
				numbered := r.OriginalPath[:len(r.OriginalPath)-len(ext)] + "_1" + ext
				moved, target = append(moved, r.MovedPath), append(target, numbered)
				want[numbered] = want[r.MovedPath]
				delete(want, r.MovedPath)
				require.NoError(t, store.SetDuplicateRestorePath(r.ID, numbered))
			}
			// Only the first name is taken, so the other file could get its own name back.
			require.NoError(t, os.WriteFile(records[0].OriginalPath, []byte("newer"), 0o644))
			want[records[0].OriginalPath] = snapshot(t, dir)[records[0].OriginalPath]
			tt.crash(t, moved, target)

			undone, err := NewApp(store).undoDuplicateMove(ctx, dir, noProgress)
			require.NoError(t, err)
			require.Empty(t, undone.Errors)
			require.Empty(t, undone.Missing)
			require.Equal(t, 2, undone.Restored)
			require.ElementsMatch(t, target, undone.Renamed)
			require.Equal(t, want, snapshot(t, dir), "the pair must match, with no leftovers")
			left, err := store.GetLastDuplicateMoves(dir)
			require.NoError(t, err)
			require.Empty(t, left)
		})
	}
}
