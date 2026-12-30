package storage

import (
	"context"
	"cullsnap/internal/logger"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
)

// upgradeStep is one numbered change to the database layout.
type upgradeStep struct {
	name  string
	apply func(tx *sql.Tx) error
}

// queryer is what *sql.Conn, *sql.Tx and *sql.DB share for reading one row.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// upgradeDatabase runs the steps the database has not had yet, all in one
// transaction. A database that holds tables is backed up first. A database from
// a newer version of the app is left as it is.
func upgradeDatabase(db *sql.DB, dbPath string, steps []upgradeStep) (err error) {
	ctx := context.Background()

	// A new ":memory:" database exists on one connection only, so everything
	// except the backup of an existing file uses this one.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to get a database connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to release database connection: %w", closeErr))
		}
	}()

	version, err := userVersion(ctx, conn)
	if err != nil {
		return err
	}
	if !needsUpgrade(version, len(steps)) {
		return nil
	}

	// _txlock=immediate makes this take the write lock.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("could not start the database upgrade, the database was not changed; "+
			"if another CullSnap is open, close it and start again: %w", err)
	}

	// Another process may have upgraded the file while we waited for the lock.
	version, err = userVersion(ctx, tx)
	if err != nil || !needsUpgrade(version, len(steps)) {
		return errors.Join(err, tx.Rollback())
	}

	backup, err := backupIfNotNew(ctx, db, tx, dbPath, version)
	if err != nil {
		return errors.Join(
			fmt.Errorf("could not back up the database before upgrading it, the database was not changed; "+
				"this can happen if the disk is full or failing, or %s cannot be written to: %w", filepath.Dir(dbPath), err),
			tx.Rollback())
	}

	if err := applySteps(tx, steps, version); err != nil {
		return abandonUpgrade(ctx, conn, tx, version, err, backup)
	}

	if err := tx.Commit(); err != nil {
		return abandonUpgrade(ctx, conn, tx, version, fmt.Errorf("failed to commit upgrade to step %d (%s): %w",
			len(steps), steps[len(steps)-1].name, err), backup)
	}

	if logger.Log != nil {
		logger.Log.Info("storage: upgraded database", "from", version, "to", len(steps), "backup", backup)
	}
	if backup != "" {
		// The upgrade is done, so old backups left behind must not stop the app.
		if err := pruneBackups(dbPath, backup); err != nil && logger.Log != nil {
			logger.Log.Warn("storage: failed to remove old database backups", "error", err)
		}
	}
	return nil
}

// needsUpgrade reports whether a database at version has steps left to run.
func needsUpgrade(version, latest int) bool {
	if version > latest && logger.Log != nil {
		logger.Log.Warn("storage: database is from a newer version of the app, leaving its layout as it is",
			"version", version, "known", latest)
	}
	return version < latest
}

func userVersion(ctx context.Context, q queryer) (int, error) {
	var version int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("failed to read database version: %w", err)
	}
	return version, nil
}

// backupIfNotNew backs up a database that holds tables and returns the path of
// the backup. For a new database it returns an empty path.
func backupIfNotNew(ctx context.Context, db *sql.DB, tx *sql.Tx, dbPath string, version int) (string, error) {
	var tables int
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`,
	).Scan(&tables)
	if err != nil {
		return "", fmt.Errorf("failed to list database tables: %w", err)
	}
	if tables == 0 {
		return "", nil
	}
	return makeBackup(ctx, db, dbPath, version)
}

// applySteps runs the steps after version and records each one.
func applySteps(tx *sql.Tx, steps []upgradeStep, version int) error {
	for i := version; i < len(steps); i++ {
		number, step := i+1, steps[i]
		if err := step.apply(tx); err != nil {
			return fmt.Errorf("upgrade step %d (%s) failed: %w", number, step.name, err)
		}
		// PRAGMA does not accept bound parameters.
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", number)); err != nil {
			return fmt.Errorf("failed to record upgrade step %d (%s): %w", number, step.name, err)
		}
	}
	return nil
}

// abandonUpgrade ends a failed upgrade and builds its error. If the database is
// unchanged, the backup is removed, so that repeated failed starts do not fill
// the disk. Otherwise it is kept.
func abandonUpgrade(ctx context.Context, conn *sql.Conn, tx *sql.Tx, before int, cause error, backup string) error {
	// Rollback fails if SQLite has already rolled back by itself, as it may on a
	// full disk, or if the commit failed. So the stored version decides, not this
	// error: every step changes the version in the transaction that it runs in.
	rollbackErr := tx.Rollback()
	now, err := userVersion(ctx, conn)
	if err == nil && now == before {
		err := fmt.Errorf("the database was not changed: %w", cause)
		if backup == "" {
			return err
		}
		return errors.Join(err, removeBackup(backup))
	}

	if err == nil {
		err = fmt.Errorf("the database has version %d, expected %d", now, before)
	}
	err = errors.Join(cause, fmt.Errorf("failed to undo the upgrade: %w", errors.Join(err, rollbackErr)))
	if backup != "" {
		err = fmt.Errorf("%w (a backup was kept at %s)", err, backup)
	}
	return err
}
