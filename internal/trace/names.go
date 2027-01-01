package trace

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"time"
)

// Rename follows a photo that got another name. A photo that was known at the
// new name is another file, which keeps its history but no longer its name.
//
// Lines written after since, if it is set, are about the file that took the old
// name in the meantime, and stay there.
func Rename(tx *sql.Tx, from, to string, since time.Time) error {
	if from == to {
		return nil
	}
	if _, err := tx.Exec(`UPDATE history_photos SET gone = 1 WHERE path = ? AND gone = 0`, to); err != nil {
		return fmt.Errorf("failed to give up a name in the history: %w", err)
	}
	id, err := knownPhoto(tx, from)
	if err != nil || id == 0 {
		return err
	}
	if _, err := tx.Exec(`UPDATE history_photos SET path = ? WHERE id = ?`, to, id); err != nil {
		return fmt.Errorf("failed to rename a photo in the history: %w", err)
	}
	if since.IsZero() {
		return nil
	}
	return moveLines(tx, id, from, since)
}

// Carry gives the lines written about the photo at from after since to the photo
// at to. Older lines stay with the file that had that name.
func Carry(tx *sql.Tx, from, to string, since time.Time) error {
	id, err := knownPhoto(tx, from)
	if err != nil || id == 0 || from == to {
		return err
	}
	return moveLines(tx, id, to, since)
}

// moveLines gives the lines of a photo that were written after since to the
// photo at path. It is the only place where a line's photo changes.
func moveLines(tx *sql.Tx, photo int64, path string, since time.Time) error {
	var later bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM photo_history WHERE photo_id = ? AND at > ?)`,
		photo, since.UnixMilli()).Scan(&later); err != nil {
		return fmt.Errorf("failed to look for later history: %w", err)
	}
	if !later {
		return nil
	}
	target, err := photoID(tx, path)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE photo_history SET photo_id = ? WHERE photo_id = ? AND at > ?`,
		target, photo, since.UnixMilli()); err != nil {
		return fmt.Errorf("failed to move later history: %w", err)
	}
	return nil
}

// MoveFolder follows a folder that got another name.
func MoveFolder(tx *sql.Tx, from, to string) error {
	if from == to {
		return nil
	}
	under := from + string(filepath.Separator)
	target := to + string(filepath.Separator)
	// substr counts characters, as length does, so names outside ASCII are safe.
	if _, err := tx.Exec(`UPDATE history_photos SET gone = 1 WHERE gone = 0 AND path IN
		(SELECT ?1 || substr(path, length(?2) + 1) FROM history_photos WHERE gone = 0 AND substr(path, 1, length(?2)) = ?2)`,
		target, under); err != nil {
		return fmt.Errorf("failed to give up names in the history: %w", err)
	}
	if _, err := tx.Exec(`UPDATE history_photos SET path = ?1 || substr(path, length(?2) + 1)
		WHERE substr(path, 1, length(?2)) = ?2`, target, under); err != nil {
		return fmt.Errorf("failed to move a folder in the history: %w", err)
	}
	if _, err := tx.Exec(`UPDATE ai_runs SET dir = CASE WHEN dir = ?1 THEN ?2 ELSE ?3 || substr(dir, length(?4) + 1) END
		WHERE dir = ?1 OR substr(dir, 1, length(?4)) = ?4`, from, to, target, under); err != nil {
		return fmt.Errorf("failed to move the folder of runs: %w", err)
	}
	return nil
}

// ReplaceRunFolder changes the folder of the runs about exactly from.
func ReplaceRunFolder(tx *sql.Tx, from, to string) error {
	if _, err := tx.Exec(`UPDATE ai_runs SET dir = ? WHERE dir = ?`, to, from); err != nil {
		return fmt.Errorf("failed to replace the folder of runs: %w", err)
	}
	return nil
}
