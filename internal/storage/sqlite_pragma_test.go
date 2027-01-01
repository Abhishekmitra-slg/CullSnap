package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// poolConns holds every connection of the pool at once, so that each one is a
// different connection. They are released when the test ends.
func poolConns(t *testing.T, store *SQLiteStore) []*sql.Conn {
	t.Helper()
	conns := make([]*sql.Conn, maxOpenConns)
	for i := range conns {
		conn, err := store.db.Conn(context.Background())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		conns[i] = conn
	}
	return conns
}

func TestPragmasApplyToEveryConnection(t *testing.T) {
	// A space and URL characters in the folder must not break the settings.
	dbPath := filepath.Join(t.TempDir(), "Application Support #1 & 100%", "cullsnap.db")
	store := newStoreAt(t, dbPath)

	pragmas := []struct{ name, want string }{
		{"busy_timeout", "5000"},
		{"foreign_keys", "1"},
		{"journal_mode", "wal"},
		{"synchronous", "1"},
		{"cache_size", "-64000"},
		{"temp_store", "2"},
	}
	for i, conn := range poolConns(t, store) {
		for _, p := range pragmas {
			t.Run(fmt.Sprintf("conn%d/%s", i, p.name), func(t *testing.T) {
				var got string
				require.NoError(t, conn.QueryRowContext(context.Background(), "PRAGMA "+p.name).Scan(&got))
				assert.Equal(t, p.want, got)
			})
		}
	}
	assert.FileExists(t, dbPath)
}

func TestDeletingPersonClearsFacesOnEveryConnection(t *testing.T) {
	store := newStoreAt(t, filepath.Join(t.TempDir(), "cullsnap.db"))

	var clusters []int64
	for i := range maxOpenConns {
		id, err := store.SaveFaceCluster(actor(store), &FaceCluster{FolderPath: "/photos", Label: fmt.Sprintf("Person %d", i+1)})
		require.NoError(t, err)
		_, err = store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: fmt.Sprintf("/photos/%d.jpg", i), ClusterID: &id})
		require.NoError(t, err)
		clusters = append(clusters, id)
	}

	ctx := context.Background()
	for i, conn := range poolConns(t, store) {
		_, err := conn.ExecContext(ctx, "DELETE FROM face_clusters WHERE id = ?", clusters[i])
		require.NoError(t, err)
		var linked int
		require.NoError(t, conn.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM face_detections WHERE cluster_id = ?", clusters[i]).Scan(&linked))
		assert.Zero(t, linked, "connection %d left a face linked to a deleted person", i)
	}
}

// A write must wait for another one to finish instead of failing with
// "database is locked".
func TestWriteWaitsForLockOnEveryConnection(t *testing.T) {
	store := newStoreAt(t, filepath.Join(t.TempDir(), "cullsnap.db"))
	ctx := context.Background()
	conns := poolConns(t, store)

	for i, conn := range conns[1:] {
		holder, err := conns[0].BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = holder.ExecContext(ctx, "INSERT OR REPLACE INTO app_config (key, value) VALUES ('a', '1')")
		require.NoError(t, err)

		done := make(chan error, 1)
		go func() {
			_, execErr := conn.ExecContext(ctx, "INSERT OR REPLACE INTO app_config (key, value) VALUES ('b', '2')")
			done <- execErr
		}()
		select {
		case err := <-done:
			t.Errorf("connection %d did not wait for the lock: %v", i+1, err)
			require.NoError(t, holder.Commit())
		case <-time.After(100 * time.Millisecond):
			require.NoError(t, holder.Commit())
			assert.NoError(t, <-done, "connection %d", i+1)
		}
	}
}

// Versions before this one enforced foreign keys on one connection only, so a
// database can hold faces that point to a person who no longer exists.
func TestOpenRemovesLinksToDeletedPeople(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	store := newStoreAt(t, dbPath)
	kept, err := store.SaveFaceCluster(actor(store), &FaceCluster{FolderPath: "/photos", Label: "Ana"})
	require.NoError(t, err)
	_, err = store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: "/photos/kept.jpg", ClusterID: &kept})
	require.NoError(t, err)

	ctx := context.Background()
	conn, err := store.db.Conn(ctx)
	require.NoError(t, err)
	for _, query := range []string{
		"PRAGMA foreign_keys = OFF",
		`INSERT INTO face_detections (photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h)
		 VALUES ('/photos/orphan.jpg', 9999, 1, 2, 3, 4)`,
	} {
		_, err = conn.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	require.NoError(t, conn.Close())
	require.NoError(t, store.Close())

	reopened := newStoreAt(t, dbPath)

	orphan, err := reopened.GetFaceDetections("/photos/orphan.jpg")
	require.NoError(t, err)
	require.Len(t, orphan, 1, "the face itself must be kept")
	assert.Nil(t, orphan[0].ClusterID)

	linked, err := reopened.GetFaceDetections("/photos/kept.jpg")
	require.NoError(t, err)
	require.Len(t, linked, 1)
	require.NotNil(t, linked[0].ClusterID)
	assert.Equal(t, kept, *linked[0].ClusterID)

	var violations int
	require.NoError(t, reopened.db.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&violations))
	assert.Zero(t, violations)
}

func newStoreAt(t *testing.T, dbPath string) *SQLiteStore {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o700))
	store, err := NewSQLiteStore(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}
