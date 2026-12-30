package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDuplicateMoves_RestorePathSurvivesUpgradeAndRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := NewSQLiteStore(dbPath)
	require.NoError(t, err)
	id, err := store.RecordDuplicateMove(1, "/p", "/p/a.jpg", "/p/duplicates/a.jpg", 5)
	require.NoError(t, err)
	// This is how the table looked before restore_path existed.
	_, err = store.db.Exec(`ALTER TABLE duplicate_moves DROP COLUMN restore_path`)
	require.NoError(t, err)
	// Databases that old have no version, so the upgrade runs on them.
	_, err = store.db.Exec(`PRAGMA user_version = 0`)
	require.NoError(t, err)
	require.NoError(t, store.Close())

	store, err = NewSQLiteStore(dbPath)
	require.NoError(t, err)
	want := DuplicateMove{ID: id, OriginalPath: "/p/a.jpg", MovedPath: "/p/duplicates/a.jpg", Size: 5, BatchID: 1}
	moves, err := store.GetLastDuplicateMoves("/p")
	require.NoError(t, err)
	require.Equal(t, []DuplicateMove{want}, moves)
	require.NoError(t, store.SetDuplicateRestorePath(id, "/p/a_1.jpg"))
	require.NoError(t, store.Close())

	store, err = NewSQLiteStore(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	want.RestorePath = "/p/a_1.jpg"
	moves, err = store.GetLastDuplicateMoves("/p")
	require.NoError(t, err)
	require.Equal(t, []DuplicateMove{want}, moves)
}
