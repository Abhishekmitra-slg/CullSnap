package storage

import (
	"context"
	"cullsnap/internal/logger"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	// backupsToKeep is how many backups stay after a successful upgrade.
	backupsToKeep = 3
	// backupTimeLayout is the UTC time in a backup name.
	backupTimeLayout = "20060102T150405Z"
	// backupTempSuffix names the unfinished copy. A fixed name is safe because
	// only the holder of the write lock makes backups, and it means a copy left
	// by a crash is found and replaced.
	backupTempSuffix = ".backup.tmp"
)

// sqliteBackuper is the driver connection's access to SQLite's backup function.
type sqliteBackuper interface {
	NewBackup(dstURI string) (*sqlite.Backup, error)
}

// makeBackup copies the database next to itself and returns the path of the
// copy. The copy gets its final name only after it has been checked and written
// to disk. The caller must hold the write lock, so the data cannot change.
//
// A damaged database is copied as it is, under a name that pruning ignores. The
// app can often still use such a file, so the damage must not stop the upgrade.
func makeBackup(ctx context.Context, db *sql.DB, dbPath string, version int) (path string, err error) {
	temp := dbPath + backupTempSuffix
	if err := removeBackup(temp); err != nil {
		return "", fmt.Errorf("failed to remove an unfinished backup: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeBackup(temp))
		}
	}()

	// Creating the file first means the copy is never readable by other users,
	// not even while it is being written.
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("failed to create backup file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("failed to close backup file: %w", err)
	}

	start := time.Now()
	if err := copyDatabase(ctx, db, temp); err != nil {
		return "", err
	}
	if logger.Log != nil {
		logger.Log.Debug("storage: copied database before the upgrade", "took", time.Since(start))
	}
	damage, err := checkBackup(ctx, temp, version)
	if err != nil {
		return "", err
	}
	if err := syncBackup(temp); err != nil {
		return "", err
	}

	prefix := dbPath + ".backup-"
	if damage != "" {
		prefix += "damaged-"
	}
	path, err = freeBackupPath(prefix, version, time.Now().UTC())
	if err != nil {
		return "", err
	}
	if err := os.Rename(temp, path); err != nil {
		return "", fmt.Errorf("failed to name backup: %w", err)
	}
	if err := syncFolder(filepath.Dir(path)); err != nil && logger.Log != nil {
		// Some network disks cannot do this. The copy itself is already on disk.
		logger.Log.Debug("storage: could not flush the backup's folder", "error", err)
	}
	if damage != "" && logger.Log != nil {
		logger.Log.Warn("storage: database is damaged, kept a copy of it as it is", "backup", path, "damage", damage)
	}
	return path, nil
}

// copyDatabase copies the database page by page to a file. VACUUM INTO would fail
// on a damaged page. Copying the file directly would miss the write-ahead log, and
// closing the file afterwards would release SQLite's own locks on macOS and Linux.
func copyDatabase(ctx context.Context, db *sql.DB, path string) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to get a database connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to release database connection: %w", closeErr))
		}
	}()

	err = conn.Raw(func(driverConn any) error {
		source, ok := driverConn.(sqliteBackuper)
		if !ok {
			return fmt.Errorf("database driver %T cannot make backups", driverConn)
		}
		backup, err := source.NewBackup(path)
		if err != nil {
			return err
		}
		const allPages = -1
		_, stepErr := backup.Step(allPages)
		// Finish repeats the error of a failed step, in less clear words.
		if err := backup.Finish(); stepErr == nil {
			return err
		}
		return stepErr
	})
	if err != nil {
		return fmt.Errorf("failed to copy database: %w", err)
	}
	return nil
}

// checkBackup checks that the copy has the right version, and returns a
// description of the damage in it, or an empty string for a sound database.
func checkBackup(ctx context.Context, path string, version int) (damage string, err error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", fmt.Errorf("failed to open backup: %w", err)
	}
	// Closed before returning: Windows cannot rename an open file.
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to close backup: %w", closeErr))
		}
	}()

	got, err := userVersion(ctx, db)
	if err != nil {
		return "", fmt.Errorf("failed to check backup: %w", err)
	}
	if got != version {
		return "", fmt.Errorf("backup has version %d, expected %d", got, version)
	}

	var result string
	err = db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result)
	var sqliteErr *sqlite.Error
	switch {
	case errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_CORRUPT:
		return err.Error(), nil // too damaged for the check to finish
	case err != nil:
		return "", fmt.Errorf("failed to check backup: %w", err)
	case result != "ok":
		return result, nil
	}
	return "", nil
}

// syncBackup restricts the copy to its owner and flushes it to disk.
func syncBackup(path string) (err error) {
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("failed to set backup permissions: %w", err)
	}
	// Windows only flushes a handle that can write.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("failed to open backup: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to close backup: %w", closeErr))
		}
	}()
	if err := file.Sync(); err != nil {
		return fmt.Errorf("failed to write backup to disk: %w", err)
	}
	return nil
}

// syncFolder makes a rename in a folder survive a power failure. Windows has no
// such call for folders and does not need it.
func syncFolder(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open folder: %w", err)
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// freeBackupPath returns a backup name that is not taken. A taken name moves the
// time on by a second, so that the name keeps the form pruning looks for.
func freeBackupPath(prefix string, version int, at time.Time) (string, error) {
	for {
		path := fmt.Sprintf("%sv%d-%s", prefix, version, at.Format(backupTimeLayout))
		_, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", fmt.Errorf("failed to check backup name: %w", err)
		}
		at = at.Add(time.Second)
	}
}

// removeBackup deletes a backup and the side files SQLite may have left next to
// it. Files that are already gone are fine.
func removeBackup(path string) error {
	var errs []error
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("failed to remove %s: %w", path+suffix, err))
		}
	}
	return errors.Join(errs...)
}

// pruneBackups removes all but the newest backups of dbPath. The one just made
// always counts as one of those kept, even if the clock has been set back since
// the others. Only files named exactly like a backup are removed.
func pruneBackups(dbPath, justMade string) error {
	dir := filepath.Dir(dbPath)
	// Not filepath.Glob: it reads characters such as "[" in a folder name as a pattern.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("failed to list backups: %w", err)
	}

	name := regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(dbPath)) + `\.backup-v\d+-(\d{8}T\d{6}Z)$`)
	type backup struct{ name, time string }
	var older []backup
	for _, entry := range entries {
		match := name.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() || entry.Name() == filepath.Base(justMade) {
			continue
		}
		if _, err := time.Parse(backupTimeLayout, match[1]); err != nil {
			continue
		}
		older = append(older, backup{name: entry.Name(), time: match[1]})
	}
	// Newest first. The fixed-width time sorts correctly as text.
	slices.SortFunc(older, func(a, b backup) int { return strings.Compare(b.time, a.time) })

	var errs []error
	for _, old := range older[min(len(older), backupsToKeep-1):] {
		if err := os.Remove(filepath.Join(dir, old.name)); err != nil {
			errs = append(errs, fmt.Errorf("failed to remove old backup: %w", err))
			continue
		}
		if logger.Log != nil {
			logger.Log.Debug("storage: removed old database backup", "file", old.name)
		}
	}
	return errors.Join(errs...)
}
