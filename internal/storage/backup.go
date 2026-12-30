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
	"slices"
	"strings"
	"time"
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

// makeBackup copies the database next to itself and returns the path of the
// copy. The copy gets its final name only after it has been checked and written
// to disk. The caller must hold the write lock, so the data cannot change.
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

	// VACUUM INTO accepts an empty file. Creating it first means the copy is
	// never readable by other users, not even while it is being written.
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("failed to create backup file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("failed to close backup file: %w", err)
	}

	// The connection holding the write lock is inside a transaction, where
	// VACUUM is not allowed, so this runs on another one.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", temp); err != nil {
		return "", fmt.Errorf("failed to copy database: %w", err)
	}
	if err := checkBackup(ctx, temp, version); err != nil {
		return "", err
	}
	if err := syncBackup(temp); err != nil {
		return "", err
	}

	path, err = freeBackupPath(dbPath, version, time.Now().UTC())
	if err != nil {
		return "", err
	}
	if err := os.Rename(temp, path); err != nil {
		return "", fmt.Errorf("failed to name backup: %w", err)
	}
	return path, nil
}

// checkBackup verifies that the copy is a sound database of the same version.
func checkBackup(ctx context.Context, path string, version int) (err error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("failed to open backup: %w", err)
	}
	// Closed before returning: Windows cannot rename an open file.
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to close backup: %w", closeErr))
		}
	}()

	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return fmt.Errorf("failed to check backup: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("backup is damaged: %s", result)
	}
	got, err := userVersion(ctx, db)
	if err != nil {
		return fmt.Errorf("failed to check backup: %w", err)
	}
	if got != version {
		return fmt.Errorf("backup has version %d, expected %d", got, version)
	}
	return nil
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

// freeBackupPath returns a backup name that is not taken. A taken name moves the
// time on by a second, so that the name keeps the form pruning looks for.
func freeBackupPath(dbPath string, version int, at time.Time) (string, error) {
	for {
		path := fmt.Sprintf("%s.backup-v%d-%s", dbPath, version, at.Format(backupTimeLayout))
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
