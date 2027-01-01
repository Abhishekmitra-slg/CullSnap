package storage

import (
	"cullsnap/internal/logger"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDuplicateMoves_RestorePathSurvivesUpgradeAndRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := NewSQLiteStore(dbPath)
	require.NoError(t, err)
	id, err := store.RecordDuplicateMove(actor(store), 1, "/p", "/p/a.jpg", "/p/duplicates/a.jpg", 5)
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

func TestMarksWithoutReadableDate(t *testing.T) {
	require.NoError(t, logger.Init(os.DevNull))
	for name, value := range map[string]any{"empty": nil, "not a date": "yesterday"} {
		t.Run(name, func(t *testing.T) {
			store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			_, err = store.db.Exec(`INSERT INTO rejected (path, rejected_at) VALUES ('/p/a.jpg', ?)`, value)
			require.NoError(t, err)

			at, err := store.RejectedAt("/p/a.jpg")
			require.NoError(t, err)
			require.True(t, at.IsZero())

			require.NoError(t, store.MovePhotoData("/p/a.jpg", "/p/a_1.jpg", time.Now()))
			var path string
			require.NoError(t, store.db.QueryRow(`SELECT path FROM rejected`).Scan(&path))
			require.Equal(t, "/p/a_1.jpg", path)
		})
	}
}
