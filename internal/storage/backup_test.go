package storage

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func TestFailedBackupLeavesDatabaseUnchanged(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	// A folder with something in it cannot be replaced by the temporary copy.
	require.NoError(t, os.MkdirAll(filepath.Join(dbPath+backupTempSuffix, "in-the-way"), 0o700))
	db := openRaw(t, dbPath)

	// The failing step would give a different error if any step ran.
	err := upgradeDatabase(db, dbPath, []upgradeStep{failingStep})

	require.ErrorContains(t, err, "the database was not changed")
	assert.NotErrorIs(t, err, errStep)
	assertUntouched(t, db)
	assert.Equal(t, []string{dbPath + backupTempSuffix}, backupFiles(t, dbPath))
}

// A copy limited to one page fails the way a full disk does.
func TestCopyReportsFullDisk(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	db := openRaw(t, dbPath)

	err := copyDatabase(context.Background(), db, dbPath+".copy?_pragma=max_page_count(1)")

	var sqliteErr *sqlite.Error
	require.ErrorAs(t, err, &sqliteErr)
	assert.Equal(t, sqlite3.SQLITE_FULL, sqliteErr.Code())
	assert.Equal(t, 1, strings.Count(err.Error(), "disk is full"), "said once: %v", err)
	// The connections still work, so the app can be started again.
	assertUntouched(t, db)
	require.NoError(t, copyDatabase(context.Background(), db, dbPath+".copy2"))
}

func TestLeftoverTemporaryBackupIsReplaced(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	require.NoError(t, os.WriteFile(dbPath+backupTempSuffix, []byte("half a copy"), 0o600))

	require.NoError(t, upgradeDatabase(openRaw(t, dbPath), dbPath, upgradeSteps))

	backups := backupFiles(t, dbPath)
	require.Len(t, backups, 1)
	assert.NotEqual(t, dbPath+backupTempSuffix, backups[0])
	assertUntouched(t, openRaw(t, backups[0]))
}

// damageTable overwrites the first page of a table with bytes that are not a page.
func damageTable(t *testing.T, path, table string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	var page, size int64
	require.NoError(t, db.QueryRow("SELECT rootpage FROM sqlite_master WHERE name = ?", table).Scan(&page))
	require.NoError(t, db.QueryRow("PRAGMA page_size").Scan(&size))
	require.NoError(t, db.Close())

	file, err := os.OpenFile(path, os.O_RDWR, 0)
	require.NoError(t, err)
	_, err = file.WriteAt(bytes.Repeat([]byte{0xA5}, int(size)), (page-1)*size)
	require.NoError(t, err)
	require.NoError(t, file.Close())
}

// Older versions open a database with a damaged page and work with the rest of
// it, so an upgrade must not lock the user out.
func TestDamagedDatabaseStillOpens(t *testing.T) {
	// The last two are also touched by the repairs on every open.
	for _, table := range []string{"cloud_mirrors", "face_detections", "scoring_plugins"} {
		t.Run(table, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
			writeReleaseDatabase(t, "v2.16.4", dbPath)
			damageTable(t, dbPath, table)
			damaged, err := os.ReadFile(dbPath)
			require.NoError(t, err)

			for range 2 {
				store := newStoreAt(t, dbPath)
				assertLatestVersion(t, store)
				ratings, err := store.GetRatingsInDirectory(releaseFolder)
				require.NoError(t, err)
				assert.Len(t, ratings, 3)
				require.NoError(t, store.SaveRating(actor(store), releasePhoto, 5))
				require.NoError(t, store.Close())
			}

			backups := backupFiles(t, dbPath)
			require.Len(t, backups, 1)
			assert.Regexp(t, `\.backup-damaged-v0-\d{8}T\d{6}Z$`, backups[0])
			kept, err := os.ReadFile(backups[0])
			require.NoError(t, err)
			require.Len(t, kept, len(damaged))
			// SQLite updates counters in the first page, the rest is the same.
			assert.True(t, bytes.Equal(damaged[4096:], kept[4096:]), "the copy must hold the file as it was")
		})
	}
}

// The newest changes may be in the write-ahead log only.
func TestBackupIncludesWriteAheadLog(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	db := openRaw(t, dbPath)
	_, err := db.Exec("INSERT INTO app_config (key, value) VALUES ('recent', 'yes')")
	require.NoError(t, err)
	info, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err)
	require.NotZero(t, info.Size())

	require.NoError(t, upgradeDatabase(db, dbPath, upgradeSteps))

	backups := backupFiles(t, dbPath)
	require.Len(t, backups, 1)
	assert.Equal(t, "yes", queryString(t, openRaw(t, backups[0]), "SELECT value FROM app_config WHERE key = 'recent'"))
}

func TestFreeBackupPathNeverReturnsATakenName(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	taken := dbPath + ".backup-v1-20261231T235959Z"
	require.NoError(t, os.WriteFile(taken, nil, 0o600))

	got, err := freeBackupPath(dbPath+".backup-", 1, at)

	require.NoError(t, err)
	assert.Equal(t, dbPath+".backup-v1-20270101T000000Z", got)
}

func TestPruneBackups(t *testing.T) {
	const made = "c.db.backup-v10-20260105T000000Z"
	unrelated := []string{
		"c.db",
		"c.db-wal",
		"c.db.backup.tmp",
		"c.db.backup-v1-20200101T000000Z.zip",
		"c.db.backup-v1-20200101T000000",
		"c.db.backup-vx-20200101T000000Z",
		"c.db.backup-v1-20209999T000000Z",
		"cXdb.backup-v1-20200101T000000Z",
		"old-c.db.backup-v1-20200101T000000Z",
		"c.db.backup-damaged-v1-20200101T000000Z",
	}
	tests := []struct {
		name          string
		backups, kept []string
	}{
		{
			name: "keeps the three newest by time, not version",
			backups: []string{
				"c.db.backup-v9-20260101T000000Z",
				"c.db.backup-v2-20260102T000000Z",
				"c.db.backup-v10-20260103T000000Z",
				"c.db.backup-v1-20260104T000000Z",
				made,
			},
			kept: []string{"c.db.backup-v10-20260103T000000Z", "c.db.backup-v1-20260104T000000Z", made},
		},
		{
			name: "keeps the one just made when the clock went back",
			backups: []string{
				"c.db.backup-v1-20270101T000000Z",
				"c.db.backup-v1-20270102T000000Z",
				"c.db.backup-v1-20270103T000000Z",
				made,
			},
			kept: []string{"c.db.backup-v1-20270102T000000Z", "c.db.backup-v1-20270103T000000Z", made},
		},
		{name: "fewer than the limit", backups: []string{made}, kept: []string{made}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "[a]")
			require.NoError(t, os.MkdirAll(dir, 0o700))
			for _, name := range append(append([]string{}, unrelated...), tc.backups...) {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
			}
			// A folder named like a backup is not one.
			folder := "c.db.backup-v1-20190101T000000Z"
			require.NoError(t, os.Mkdir(filepath.Join(dir, folder), 0o700))

			require.NoError(t, pruneBackups(filepath.Join(dir, "c.db"), filepath.Join(dir, made)))

			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			var left []string
			for _, e := range entries {
				left = append(left, e.Name())
			}
			want := append(append([]string{folder}, unrelated...), tc.kept...)
			assert.ElementsMatch(t, want, left)
		})
	}
}
