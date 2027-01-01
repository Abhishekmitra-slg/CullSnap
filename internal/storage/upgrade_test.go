package storage

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openRaw opens the database the way the store does, without upgrading it.
func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+connectionParams)
	require.NoError(t, err)
	db.SetMaxOpenConns(maxOpenConns)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Ping())
	return db
}

// makeOldDatabase creates a file as versions before numbered upgrades left it:
// tables, data and user_version 0.
func makeOldDatabase(t *testing.T, path string) {
	t.Helper()
	db := openRaw(t, path)
	tx, err := db.Begin()
	require.NoError(t, err)
	require.NoError(t, createBaseline(tx))
	_, err = tx.Exec("INSERT INTO app_config (key, value) VALUES ('kept', 'before')")
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NoError(t, db.Close())
}

// backupFiles returns every file in the folder of dbPath that belongs to a backup.
func backupFiles(t *testing.T, dbPath string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(dbPath))
	require.NoError(t, err)
	var found []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(dbPath)+".backup") {
			found = append(found, filepath.Join(filepath.Dir(dbPath), e.Name()))
		}
	}
	return found
}

func queryString(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var got string
	require.NoError(t, db.QueryRow(query).Scan(&got))
	return got
}

// assertUntouched checks that an old database has its old schema, data and version.
func assertUntouched(t *testing.T, db *sql.DB) {
	t.Helper()
	assert.Equal(t, "0", queryString(t, db, "PRAGMA user_version"))
	assert.Equal(t, "before", queryString(t, db, "SELECT value FROM app_config WHERE key = 'kept'"))
	assert.Equal(t, "0", queryString(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE name = 'added'"))
}

func sqlStep(name, query string) upgradeStep {
	return upgradeStep{name: name, apply: func(tx *sql.Tx) error {
		_, err := tx.Exec(query)
		return err
	}}
}

// changingStep changes both the schema and the data.
var changingStep = upgradeStep{name: "change", apply: func(tx *sql.Tx) error {
	if _, err := tx.Exec("CREATE TABLE added (n INTEGER)"); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE app_config SET value = 'after' WHERE key = 'kept'")
	return err
}}

var errStep = errors.New("step broke")

var failingStep = upgradeStep{name: "explode", apply: func(*sql.Tx) error { return errStep }}

func TestNewDatabaseGetsLatestVersionWithoutBackup(t *testing.T) {
	for _, name := range []string{"file", "memory"} {
		t.Run(name, func(t *testing.T) {
			dbPath := ":memory:"
			if name == "file" {
				dbPath = filepath.Join(t.TempDir(), "cullsnap.db")
			}
			store, err := NewSQLiteStore(dbPath)
			require.NoError(t, err)
			t.Cleanup(func() { _ = store.Close() })

			var version int
			require.NoError(t, store.db.QueryRow("PRAGMA user_version").Scan(&version))
			assert.Equal(t, len(upgradeSteps), version)
			require.NoError(t, store.SetConfig("a", "b"))
			if name == "file" {
				assert.Empty(t, backupFiles(t, dbPath))
			}
		})
	}
}

func TestReopeningCurrentDatabaseMakesNoBackup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	require.NoError(t, newStoreAt(t, dbPath).Close())
	newStoreAt(t, dbPath)
	assert.Empty(t, backupFiles(t, dbPath))
}

func TestOldDatabaseIsBackedUpOnce(t *testing.T) {
	// A space, a quote and URL characters in the folder must not break anything.
	for _, folder := range []string{"plain", "Application Support 'a' #1 & 100% [x]"} {
		t.Run(folder, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), folder, "cullsnap.db")
			require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o700))
			makeOldDatabase(t, dbPath)

			db := openRaw(t, dbPath)
			require.NoError(t, upgradeDatabase(db, dbPath, []upgradeStep{upgradeSteps[0], changingStep}))
			assert.Equal(t, "2", queryString(t, db, "PRAGMA user_version"))
			assert.Equal(t, "after", queryString(t, db, "SELECT value FROM app_config WHERE key = 'kept'"))

			backups := backupFiles(t, dbPath)
			require.Len(t, backups, 1)
			assert.Regexp(t, `cullsnap\.db\.backup-v0-\d{8}T\d{6}Z$`, backups[0])
			if runtime.GOOS != "windows" {
				info, err := os.Stat(backups[0])
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			}
			assertUntouched(t, openRaw(t, backups[0]))
		})
	}
}

func TestStepsRunInOrderFromStoredVersion(t *testing.T) {
	var ran []string
	record := func(name string) upgradeStep {
		return upgradeStep{name: name, apply: func(*sql.Tx) error {
			ran = append(ran, name)
			return nil
		}}
	}
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	db := openRaw(t, dbPath)
	steps := []upgradeStep{sqlStep("one", "CREATE TABLE t (n INTEGER)"), record("two"), record("three")}

	require.NoError(t, upgradeDatabase(db, dbPath, steps))
	assert.Equal(t, []string{"two", "three"}, ran)
	assert.Empty(t, backupFiles(t, dbPath))

	ran = nil
	steps = append(steps, record("four"), record("five"))
	require.NoError(t, upgradeDatabase(db, dbPath, steps))
	assert.Equal(t, []string{"four", "five"}, ran, "step one would fail if it ran again")
	assert.Equal(t, "5", queryString(t, db, "PRAGMA user_version"))
	backups := backupFiles(t, dbPath)
	require.Len(t, backups, 1)
	assert.Contains(t, backups[0], ".backup-v3-")
}

func TestFailedUpgradeChangesNothing(t *testing.T) {
	tests := []struct {
		name    string
		step    upgradeStep
		wantErr string
	}{
		{"step", failingStep, "upgrade step 3 (explode) failed"},
		{"commit", upgradeStep{name: "orphan", apply: func(tx *sql.Tx) error {
			// A deferred foreign key is only checked by COMMIT.
			if _, err := tx.Exec("PRAGMA defer_foreign_keys = ON"); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO face_detections (photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h)
				VALUES ('/p.jpg', 9999, 1, 2, 3, 4)`)
			return err
		}}, "failed to commit upgrade to step 3 (orphan)"},
		{"disk full", upgradeStep{name: "fill", apply: func(tx *sql.Tx) error {
			if _, err := tx.Exec("PRAGMA max_page_count = 1"); err != nil { // raised to the current size
				return err
			}
			_, err := tx.Exec("CREATE TABLE big AS SELECT zeroblob(1000000)")
			_, resetErr := tx.Exec("PRAGMA max_page_count = 1000000")
			return errors.Join(err, resetErr)
		}}, "upgrade step 3 (fill) failed: database or disk is full"},
		{"already rolled back", upgradeStep{name: "ends-tx", apply: func(tx *sql.Tx) error {
			// SQLite does this by itself after some errors, such as a full disk.
			_, err := tx.Exec("ROLLBACK")
			return errors.Join(err, errStep)
		}}, "upgrade step 3 (ends-tx) failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
			makeOldDatabase(t, dbPath)
			db := openRaw(t, dbPath)
			steps := []upgradeStep{upgradeSteps[0], changingStep, tc.step}

			// Twice: a failed start must leave the next one able to work.
			for range 2 {
				err := upgradeDatabase(db, dbPath, steps)
				require.ErrorContains(t, err, tc.wantErr)
				assert.ErrorContains(t, err, "the database was not changed")
				assertUntouched(t, db)
				assert.Empty(t, backupFiles(t, dbPath))
			}

			require.NoError(t, upgradeDatabase(db, dbPath, steps[:2]))
			assert.Equal(t, "2", queryString(t, db, "PRAGMA user_version"))
			assert.Len(t, backupFiles(t, dbPath), 1)
		})
	}
}

func TestBackupIsKeptWhenUpgradeCannotBeUndone(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	// Committing inside a step saves the step before it.
	step := upgradeStep{name: "commits", apply: func(tx *sql.Tx) error {
		_, err := tx.Exec("COMMIT")
		return errors.Join(err, errStep)
	}}

	err := upgradeDatabase(openRaw(t, dbPath), dbPath, []upgradeStep{changingStep, step})

	require.ErrorIs(t, err, errStep)
	assert.NotContains(t, err.Error(), "was not changed")
	backups := backupFiles(t, dbPath)
	require.Len(t, backups, 1)
	assert.ErrorContains(t, err, backups[0])
	assertUntouched(t, openRaw(t, backups[0]))
}

func TestNewerDatabaseIsLeftAlone(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	db := openRaw(t, dbPath)
	_, err := db.Exec("PRAGMA user_version = 99")
	require.NoError(t, err)
	schema := "SELECT group_concat(sql) FROM sqlite_master"
	before := queryString(t, db, schema)
	require.NoError(t, db.Close())

	store := newStoreAt(t, dbPath)

	assert.Equal(t, "99", queryString(t, store.db, "PRAGMA user_version"))
	assert.Equal(t, before, queryString(t, store.db, schema))
	assert.Empty(t, backupFiles(t, dbPath))
}

func TestConcurrentOpensUpgradeOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	makeOldDatabase(t, dbPath)
	var mu sync.Mutex
	applied := 0
	steps := []upgradeStep{upgradeSteps[0], {name: "count", apply: func(*sql.Tx) error {
		mu.Lock()
		defer mu.Unlock()
		applied++
		return nil
	}}}
	dbs := []*sql.DB{openRaw(t, dbPath), openRaw(t, dbPath)}

	errs := make([]error, len(dbs))
	var wg sync.WaitGroup
	for i, db := range dbs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = upgradeDatabase(db, dbPath, steps)
		}()
	}
	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, 1, applied)
	assert.Len(t, backupFiles(t, dbPath), 1)
}

func TestOpenRemovesStaleNIMAScoresEveryTime(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	for range 2 {
		store := newStoreAt(t, dbPath)
		assert.Equal(t, "0", queryString(t, store.db, "SELECT COUNT(*) FROM scoring_plugins"))
		// As an older version of the app would.
		_, err := store.db.Exec("INSERT INTO scoring_plugins (photo_path, plugin_name) VALUES ('/p.jpg', 'NIMA')")
		require.NoError(t, err)
		require.NoError(t, store.Close())
	}
}

// A database with the reject flag but without photo information, as builds between
// the two have it, gets the new table and keeps its rejects.
func TestUpgradeFromRejectFlag(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	db := openRaw(t, dbPath)
	require.NoError(t, upgradeDatabase(db, dbPath, upgradeSteps[:5]))
	_, err := db.Exec("INSERT INTO rejected (path, rejected_at) VALUES ('/photos/a.jpg', 0)")
	require.NoError(t, err)

	require.NoError(t, upgradeDatabase(db, dbPath, upgradeSteps))
	assert.Equal(t, strconv.Itoa(len(upgradeSteps)), queryString(t, db, "PRAGMA user_version"))
	assert.Equal(t, "/photos/a.jpg", queryString(t, db, "SELECT path FROM rejected"))
	assert.Equal(t, "0", queryString(t, db, "SELECT COUNT(*) FROM photo_info"))
}

// Keep was not recorded apart from the search's suggestion before this step, so
// every stored group counts as chosen and no mark takes a Keep back.
func TestUpgradeKeepsChoicesInStoredSimilarGroups(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cullsnap.db")
	db := openRaw(t, dbPath)
	before := 12 // the steps before addSimilarReason
	require.NoError(t, upgradeDatabase(db, dbPath, upgradeSteps[:before]))
	_, err := db.Exec("INSERT INTO similar_groups (folder_path, group_no, photo_path, keep) VALUES ('/photos', 0, '/photos/a.jpg', 1)")
	require.NoError(t, err)

	require.NoError(t, upgradeDatabase(db, dbPath, upgradeSteps))
	assert.Equal(t, "1", queryString(t, db, "SELECT chosen FROM similar_groups"))
}
