package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestFreeBackupPathNeverReturnsATakenName(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	taken := dbPath + ".backup-v1-20261231T235959Z"
	require.NoError(t, os.WriteFile(taken, nil, 0o600))

	got, err := freeBackupPath(dbPath, 1, at)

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
