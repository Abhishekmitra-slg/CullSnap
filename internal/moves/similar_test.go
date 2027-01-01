package moves

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// kept returns, for each photo of a group, the name of its first file and whether
// it stays.
func kept(g SimilarGroup) map[string]bool {
	stays := map[string]bool{}
	for i := range g.Shots {
		stays[filepath.Base(g.Shots[i].Files[0].Path)] = g.Shots[i].Keep
	}
	return stays
}

func searched(t *testing.T, a *App, dir string) *DedupeResult {
	t.Helper()
	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	require.Len(t, res.DuplicateGroups, 1)
	return res
}

func TestSimilarGroupsSurviveARestart(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2", "IMG_3")
	res := searched(t, a, dir)

	groups, err := NewApp(store).GetSimilarGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Shots, 3)
	for _, shot := range groups[0].Shots {
		require.Len(t, shot.Files, 2, "a RAW and its JPEG are one photo")
		assert.Equal(t, shot.Files[1].Path, shot.Files[0].CompanionPath)
		assert.Equal(t, shot.Keep, shot.Files[0].Path == res.DuplicateGroups[0].Keep.Files[0].Path)
		assert.Equal(t, shot.Keep, shot.Reason != "", "only the photo the search would keep is suggested")
	}

	other, err := a.GetSimilarGroups(t.TempDir())
	require.NoError(t, err)
	assert.NotNil(t, other)
	assert.Empty(t, other)
}

func TestSimilarGroupsDropWhatChanged(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2", "IMG_3")
	res := searched(t, a, dir)
	keeper := res.DuplicateGroups[0].Keep.Files[0].Path
	others := []string{res.DuplicateGroups[0].Duplicates[0].Files[0].Path, res.DuplicateGroups[0].Duplicates[1].Files[0].Path}

	// The photo that was to stay changes: another one stays in its place.
	require.NoError(t, os.Chtimes(keeper, time.Now(), time.Now().Add(time.Hour)))
	groups, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	assert.Equal(t, map[string]bool{filepath.Base(others[0]): true, filepath.Base(others[1]): false}, kept(groups[0]))

	before := snapshot(t, dir)
	_, err = a.moveDuplicates(context.Background(), dir, proposedPaths(res), noProgress)
	require.ErrorContains(t, err, "meant to stay", "the changed keeper does not count")
	_, err = a.moveDuplicates(context.Background(), dir, []string{keeper}, noProgress)
	require.ErrorContains(t, err, "changed since")
	require.Equal(t, before, snapshot(t, dir))

	// Both files of a pair: a RAW that is left is still a photo.
	require.NoError(t, os.Remove(others[0]))
	require.NoError(t, os.Remove(res.DuplicateGroups[0].Duplicates[0].Files[1].Path))
	groups, err = a.GetSimilarGroups(dir)
	require.NoError(t, err)
	assert.Empty(t, groups, "one photo is no group")
}

func TestSimilarShotsMoveWithTheFilesTheyHaveNow(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	res := searched(t, a, dir)
	paths := proposedPaths(res)
	name := filepath.Base(paths[0])
	edits := filepath.Join(dir, name[:len(name)-len(filepath.Ext(name))]+".xmp")
	require.NoError(t, os.WriteFile(edits, []byte("<x/>"), 0o644))

	moved, err := a.moveDuplicates(context.Background(), dir, paths, noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	assert.Len(t, moved.Moved, 3, "the edit file that appeared since the search goes along")
	assert.NoFileExists(t, edits)

	// Undone, the group is there again without a new search.
	_, err = a.undoDuplicateMove(context.Background(), dir, noProgress)
	require.NoError(t, err)
	groups, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 1)
}

func TestSetSimilarKeep(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	res := searched(t, a, dir)
	keeper := res.DuplicateGroups[0].Keep.Files[0].Path
	other := res.DuplicateGroups[0].Duplicates[0].Files[1].Path // the RAW stands for its photo too

	require.ErrorContains(t, a.SetSimilarKeep(dir, keeper, false), "has to stay")
	require.NoError(t, a.SetSimilarKeep(dir, other, true))
	require.NoError(t, a.SetSimilarKeep(dir, keeper, false))
	groups, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{filepath.Base(keeper): false, filepath.Base(res.DuplicateGroups[0].Duplicates[0].Files[0].Path): true}, kept(groups[0]))
	require.Error(t, a.SetSimilarKeep(dir, filepath.Join(dir, "none.jpg"), true))

	// What the search proposed now holds a photo that is to stay.
	_, err = a.moveDuplicates(context.Background(), dir, proposedPaths(res), noProgress)
	require.ErrorContains(t, err, "meant to stay")

	// The photo the search would have kept can now be moved.
	paths := []string{keeper, res.DuplicateGroups[0].Keep.Files[1].Path}
	moved, err := a.moveDuplicates(context.Background(), dir, paths, noProgress)
	require.NoError(t, err)
	assert.Len(t, moved.Moved, 2)
}
