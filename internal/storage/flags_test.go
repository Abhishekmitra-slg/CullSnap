package storage

import (
	"math/rand/v2"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func flagsOf(t *testing.T, store *SQLiteStore, dir string) (picked, rejected []string) {
	t.Helper()
	selections, err := store.GetSelections(dir)
	require.NoError(t, err)
	for path := range selections {
		picked = append(picked, path)
	}
	rejected, err = store.GetRejectedInDirectory(dir)
	require.NoError(t, err)
	return picked, rejected
}

// rowsInBoth counts photos that the database holds as picked and as rejected.
func rowsInBoth(t *testing.T, store *SQLiteStore) (count int) {
	t.Helper()
	require.NoError(t, store.db.QueryRow(`SELECT COUNT(*) FROM rejected JOIN selections USING (path)`).Scan(&count))
	return count
}

func TestSetFlags(t *testing.T) {
	store := newMoveStore(t)
	dir := filepath.Join(t.TempDir(), "shoot")
	a, b := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "sub", "b.jpg")

	require.NoError(t, store.SetFlags(actor(store), []string{a, b}, dir, FlagReject))
	picked, rejected := flagsOf(t, store, dir)
	assert.Empty(t, picked)
	assert.Equal(t, []string{a, b}, rejected)

	require.NoError(t, store.SetFlags(actor(store), []string{a}, dir, FlagPick))
	picked, rejected = flagsOf(t, store, dir)
	assert.Equal(t, []string{a}, picked)
	assert.Equal(t, []string{b}, rejected)

	require.NoError(t, store.SetFlags(actor(store), []string{a, b}, dir, FlagNone))
	picked, rejected = flagsOf(t, store, dir)
	assert.Empty(t, picked)
	assert.Empty(t, rejected)

	require.NoError(t, store.SetFlags(actor(store), nil, dir, FlagReject))
	require.Error(t, store.SetFlags(actor(store), []string{a}, dir, Flag("maybe")))
}

// The window's pick key still calls SaveSelection.
func TestSaveSelectionClearsTheReject(t *testing.T) {
	for _, selected := range []bool{true, false} {
		store := newMoveStore(t)
		dir := t.TempDir()
		a := filepath.Join(dir, "a.jpg")
		require.NoError(t, store.SetFlags(actor(store), []string{a}, dir, FlagReject))
		require.NoError(t, store.SaveSelection(actor(store), a, dir, selected))
		_, rejected := flagsOf(t, store, dir)
		assert.Empty(t, rejected, "selected=%v", selected)
		assert.Zero(t, rowsInBoth(t, store))
	}
}

func TestSetFlagsNeverLeavesBoth(t *testing.T) {
	store := newMoveStore(t)
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg"), filepath.Join(dir, "c.jpg")}
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed sequence repeats a failure
	for range 1000 {
		chosen := paths[random.IntN(len(paths)):]
		if random.IntN(2) == 0 {
			require.NoError(t, store.SaveSelection(actor(store), chosen[0], dir, random.IntN(2) == 0))
		} else {
			flags := []Flag{FlagPick, FlagReject, FlagNone}
			require.NoError(t, store.SetFlags(actor(store), chosen, dir, flags[random.IntN(len(flags))]))
		}
		require.Zero(t, rowsInBoth(t, store))
	}
}

// An older version picks a photo without knowing that it is rejected.
func TestPickWinsOverReject(t *testing.T) {
	store := newMoveStore(t)
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jpg")
	require.NoError(t, store.SetFlags(actor(store), []string{a}, dir, FlagReject))
	_, err := store.db.Exec(`INSERT INTO selections (path, session_id, selected_at) VALUES (?, ?, 0)`, a, dir)
	require.NoError(t, err)
	_, rejected := flagsOf(t, store, dir)
	assert.Empty(t, rejected)
}

// Rejected photos get moved, so a folder with a similar name must not match.
func TestGetRejectedInDirectoryMatchesExactly(t *testing.T) {
	store := newMoveStore(t)
	root := t.TempDir()
	dir := filepath.Join(root, "a_b")
	inside := filepath.Join(dir, "p.jpg")
	all := []string{inside, filepath.Join(root, "aXb", "p.jpg"), filepath.Join(root, "A_B", "p.jpg"), filepath.Join(root, "a_b2", "p.jpg")}
	require.NoError(t, store.SetFlags(actor(store), all, root, FlagReject))
	rejected, err := store.GetRejectedInDirectory(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{inside}, rejected)
}

func TestSaveRatings(t *testing.T) {
	store := newMoveStore(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	require.NoError(t, store.SaveRatings(actor(store), []string{a, b}, 4))
	ratings, err := store.GetRatingsInDirectory(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{a: 4, b: 4}, ratings)

	require.NoError(t, store.SaveRatings(actor(store), []string{a}, 0))
	ratings, err = store.GetRatingsInDirectory(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{b: 4}, ratings)
}

// Marking many photos is one step: a failure halfway changes none of them.
func TestFlagsAndRatingsAreAllOrNothing(t *testing.T) {
	store := newMoveStore(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	for _, table := range []string{"rejected", "ratings"} {
		_, err := store.db.Exec(`CREATE TRIGGER fail_` + table + ` BEFORE INSERT ON ` + table +
			` WHEN NEW.path LIKE '%b.jpg' BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
		require.NoError(t, err)
	}
	require.NoError(t, store.SaveSelection(actor(store), a, dir, true))

	require.ErrorContains(t, store.SetFlags(actor(store), []string{a, b}, dir, FlagReject), "disk full")
	require.ErrorContains(t, store.SaveRatings(actor(store), []string{a, b}, 3), "disk full")

	picked, rejected := flagsOf(t, store, dir)
	assert.Equal(t, []string{a}, picked)
	assert.Empty(t, rejected)
	ratings, err := store.GetRatingsInDirectory(dir)
	require.NoError(t, err)
	assert.Empty(t, ratings)
}
