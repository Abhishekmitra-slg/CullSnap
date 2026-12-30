package dedupe

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DuplicatesDirName is the subfolder that receives moved duplicates.
const DuplicatesDirName = "duplicates"

// maxNameAttempts bounds the search for a free file name.
const maxNameAttempts = 100000

// Tests replace these to simulate file systems that report misleading errors.
var (
	renameFile   = os.Rename
	removeSource = os.Remove
)

// IsDuplicatesDir reports whether a folder name refers to the duplicates folder.
// The comparison ignores case because macOS and Windows file systems usually do:
// there, "Duplicates" and "duplicates" are the same folder.
func IsDuplicatesDir(name string) bool {
	return strings.EqualFold(name, DuplicatesDirName)
}

// MoveJournal persists moves so that they can be undone, even after a restart.
type MoveJournal interface {
	// RecordMove is called before the file moves, so that a crash can never
	// leave a moved file without a record. An error stops the move.
	RecordMove(originalPath, movedPath string, size int64) (int64, error)
	// ForgetMove removes a record whose move did not happen.
	ForgetMove(id int64) error
}

// Move describes one completed move.
type Move struct {
	OriginalPath string
	MovedPath    string
}

// MoveDuplicate moves a photo into a "duplicates" subfolder of its own folder.
// It never replaces a file: if the name is taken, the photo gets a numbered name.
// A nil journal makes the move without recording it.
func MoveDuplicate(originalPath string, journal MoveJournal) (string, error) {
	dir := filepath.Dir(originalPath)
	if IsDuplicatesDir(filepath.Base(dir)) {
		return "", fmt.Errorf("failed to move %s: it is already in a duplicates folder", originalPath)
	}
	// Check the source first so a bad path does not leave an empty folder behind.
	if _, err := os.Lstat(originalPath); err != nil {
		return "", fmt.Errorf("failed to inspect duplicate: %w", err)
	}

	dupeDir := filepath.Join(dir, DuplicatesDirName)
	if err := os.MkdirAll(dupeDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create duplicates dir: %w", err)
	}
	return moveWithoutReplacing(originalPath, filepath.Join(dupeDir, filepath.Base(originalPath)), journal)
}

// MoveDuplicates moves the given photos one by one. It returns every completed
// move even when it is cancelled or some files fail, so callers can report and
// undo exactly what happened. A cancellation is the last error in the slice.
func MoveDuplicates(ctx context.Context, paths []string, journal MoveJournal, progressCallback func(current, total int, message string)) ([]Move, []error) {
	var moves []Move
	var errs []error
	for i, path := range paths {
		if err := ctx.Err(); err != nil {
			return moves, append(errs, err)
		}
		movedPath, err := MoveDuplicate(path, journal)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to move %s: %w", path, err))
		} else {
			moves = append(moves, Move{OriginalPath: path, MovedPath: movedPath})
		}
		if progressCallback != nil {
			progressCallback(i+1, len(paths), "Moving duplicate files...")
		}
	}
	return moves, errs
}

// RestoreDuplicate moves a photo back to its original path and returns where it
// ended up. If another file now has the original name, the photo is restored
// next to it under a numbered name instead of replacing it.
func RestoreDuplicate(movedPath, originalPath string) (string, error) {
	restoredPath, err := moveWithoutReplacing(movedPath, originalPath, nil)
	if err != nil {
		return "", err
	}
	removeEmptyDuplicatesDir(filepath.Dir(movedPath))
	return restoredPath, nil
}

// removeEmptyDuplicatesDir tidies up after an undo. os.Remove only deletes empty
// folders, so remaining files are safe. It would also delete a link to a folder
// that still has photos in it, so a folder that the user linked is left alone.
func removeEmptyDuplicatesDir(dir string) {
	if !IsDuplicatesDir(filepath.Base(dir)) {
		return
	}
	info, err := os.Lstat(dir)
	if err == nil && info.IsDir() {
		err = os.Remove(dir)
	}
	if err != nil && logger.Log != nil {
		logger.Log.Debug("dedupe: duplicates folder kept", "path", dir, "reason", err)
	}
}

// moveWithoutReplacing moves src to wanted, or to a numbered variant if wanted is taken.
//
// os.Rename silently replaces its target, and checking for the target first would
// leave a race. Instead the name is reserved with an exclusive create, and only that
// empty reservation is ever replaced. Hard links would also work, but the exFAT
// format used by most memory cards does not support them.
func moveWithoutReplacing(src, wanted string, journal MoveJournal) (movedPath string, err error) {
	info, err := os.Lstat(src)
	if err != nil {
		return "", fmt.Errorf("failed to inspect source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("failed to move %s: not a regular file", src)
	}

	dst, err := reserveName(wanted)
	if err != nil {
		return "", err
	}
	recorded := false
	var recordID int64
	defer func() {
		if err == nil {
			return
		}
		// dst is only our own reservation or an unfinished copy as long as src is
		// still there. Otherwise dst could be the last copy, so keep it and its record.
		if _, statErr := os.Lstat(src); statErr != nil {
			err = errors.Join(err, fmt.Errorf("kept %s because the source is not readable: %w", dst, statErr))
			return
		}
		if removeErr := os.Remove(dst); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove unfinished file: %w", removeErr))
		}
		if recorded {
			if forgetErr := journal.ForgetMove(recordID); forgetErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to clear move record: %w", forgetErr))
			}
		}
	}()

	if journal != nil {
		if recordID, err = journal.RecordMove(src, dst, info.Size()); err != nil {
			return "", fmt.Errorf("failed to record move: %w", err)
		}
		recorded = true
	}

	renameErr := renameFile(src, dst)
	if renameErr == nil || movedDespiteError(src, dst, info) {
		if logger.Log != nil {
			logger.Log.Debug("dedupe: moved file", "from", src, "to", dst)
		}
		return dst, nil
	}

	// Rename cannot cross file systems, so fall back to copy and delete.
	if logger.Log != nil {
		logger.Log.Debug("dedupe: rename failed, copying instead", "from", src, "to", dst, "error", renameErr)
	}
	if err = copyFile(src, dst); err != nil {
		return "", fmt.Errorf("failed to copy after rename failed (%w): %w", renameErr, err)
	}
	if err = os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
		return "", fmt.Errorf("failed to preserve modification time: %w", err)
	}
	if err = removeSource(src); err != nil && !movedDespiteError(src, dst, info) {
		return "", fmt.Errorf("failed to remove original post-copy: %w", err)
	}
	return dst, nil
}

// movedDespiteError reports whether dst holds the complete file and src is gone,
// even though the file system returned an error. Network drives can do that when
// the reply to a successful request is lost. dst is then the only copy.
func movedDespiteError(src, dst string, original os.FileInfo) bool {
	moved, err := os.Lstat(dst)
	if err != nil {
		return false
	}
	if os.SameFile(original, moved) {
		return true
	}
	_, err = os.Lstat(src)
	return errors.Is(err, os.ErrNotExist) && moved.Size() == original.Size()
}

// reserveName creates an empty file at wanted, or at the first free numbered
// variant (photo_1.jpg, photo_2.jpg, ...), and returns its path.
func reserveName(wanted string) (string, error) {
	ext := filepath.Ext(wanted)
	stem := strings.TrimSuffix(wanted, ext)
	candidate := wanted
	for i := 1; i <= maxNameAttempts; i++ {
		f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			if err := f.Close(); err != nil {
				return "", errors.Join(fmt.Errorf("failed to reserve %s: %w", candidate, err), os.Remove(candidate))
			}
			return candidate, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("failed to reserve %s: %w", candidate, err)
		}
		candidate = fmt.Sprintf("%s_%d%s", stem, i, ext)
	}
	return "", fmt.Errorf("failed to find a free name for %s", wanted)
}

// copyFile is a utility for cross-device fallback. dst is truncated, so callers
// must own it.
func copyFile(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := in.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		cerr := out.Close()
		if err == nil {
			err = cerr
		}
	}()

	if _, err = io.Copy(out, in); err != nil {
		return err
	}

	err = out.Sync()
	return err
}
