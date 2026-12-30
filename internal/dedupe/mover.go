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

// MoveDuplicate moves the files of one photo into a "duplicates" subfolder of
// their own folder. It never replaces a file: if a name is taken, all files of the
// photo get the same number, so that a RAW and its JPEG still match.
//
// The files move together or not at all. If one fails, the others go back. The
// returned moves are the files that are at a new place when it returns; on error
// that is normally none. A nil journal makes the move without recording it.
func MoveDuplicate(files []string, journal MoveJournal) ([]Move, error) {
	requests := make([]Move, 0, len(files))
	for _, path := range files {
		dir := filepath.Dir(path)
		if IsDuplicatesDir(filepath.Base(dir)) {
			return nil, fmt.Errorf("failed to move %s: it is already in a duplicates folder", path)
		}
		// Check the source first so a bad path does not leave an empty folder behind.
		if _, err := os.Lstat(path); err != nil {
			return nil, fmt.Errorf("failed to inspect duplicate: %w", err)
		}
		requests = append(requests, Move{
			OriginalPath: path,
			MovedPath:    filepath.Join(dir, DuplicatesDirName, filepath.Base(path)),
		})
	}
	for _, request := range requests {
		if err := os.MkdirAll(filepath.Dir(request.MovedPath), 0o755); err != nil {
			return nil, fmt.Errorf("failed to create duplicates dir: %w", err)
		}
	}
	return moveTogether(requests, journal)
}

// MoveDuplicates moves the given photos one by one, each as a list of its files.
// It returns every completed move even when it is cancelled or some photos fail,
// so callers can report and undo exactly what happened. Cancelling never splits a
// photo. A cancellation is the last error in the slice.
func MoveDuplicates(ctx context.Context, photos [][]string, journal MoveJournal, progressCallback func(current, total int, message string)) ([]Move, []error) {
	var moves []Move
	var errs []error
	for i, files := range photos {
		if err := ctx.Err(); err != nil {
			return moves, append(errs, err)
		}
		moved, err := MoveDuplicate(files, journal)
		moves = append(moves, moved...)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to move %s: %w", strings.Join(files, " and "), err))
		}
		if progressCallback != nil {
			progressCallback(i+1, len(photos), "Moving duplicate files...")
		}
	}
	return moves, errs
}

// RestoreDuplicate moves the files of one photo back to their original paths,
// together or not at all. In the result, MovedPath is where a file came from and
// OriginalPath is where it is now. If another file has an original name by now, all
// files of the photo are restored under the same numbered name instead.
func RestoreDuplicate(files []Move) ([]Move, error) {
	requests := make([]Move, 0, len(files))
	for _, file := range files {
		requests = append(requests, Move{OriginalPath: file.MovedPath, MovedPath: file.OriginalPath})
	}
	moves, err := moveTogether(requests, nil)

	restored := make([]Move, 0, len(moves))
	for _, move := range moves {
		restored = append(restored, Move{OriginalPath: move.MovedPath, MovedPath: move.OriginalPath})
		removeEmptyDuplicatesDir(filepath.Dir(move.OriginalPath))
	}
	return restored, err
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

// pendingMove is a move whose target name is reserved.
type pendingMove struct {
	src, dst string
	info     os.FileInfo
	recordID int64
}

// moveTogether moves every request, or none of them. MovedPath is the wanted name
// and can change to a numbered one. The returned moves are the files that are at a
// new place, which on error is only a file that could not be moved back.
//
// os.Rename silently replaces its target, and checking for the target first would
// leave a race. Instead names are reserved with an exclusive create, and only those
// empty reservations are ever replaced. Hard links would also work, but the exFAT
// format used by most memory cards does not support them.
func moveTogether(requests []Move, journal MoveJournal) ([]Move, error) {
	pending := make([]*pendingMove, 0, len(requests))
	wanted := make([]string, 0, len(requests))
	for _, request := range requests {
		info, err := os.Lstat(request.OriginalPath)
		if err != nil {
			return nil, fmt.Errorf("failed to inspect source: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("failed to move %s: not a regular file", request.OriginalPath)
		}
		pending = append(pending, &pendingMove{src: request.OriginalPath, info: info})
		wanted = append(wanted, request.MovedPath)
	}

	names, err := reserveNames(wanted)
	if err != nil {
		return nil, err
	}
	for i, name := range names {
		pending[i].dst = name
	}

	for i, p := range pending {
		if moveErr := p.move(journal); moveErr != nil {
			// The later sources were not touched, so these are our own empty files.
			unused := removeAll(names[i+1:])
			left, rollbackErr := moveBack(pending[:i], journal)
			return left, errors.Join(moveErr, unused, rollbackErr)
		}
	}

	moves := make([]Move, 0, len(pending))
	for _, p := range pending {
		moves = append(moves, Move{OriginalPath: p.src, MovedPath: p.dst})
	}
	return moves, nil
}

// moveBack undoes completed moves after another file of the same photo failed.
// It returns the files that could not go back. Their records stay, so that the
// user can still undo them.
func moveBack(done []*pendingMove, journal MoveJournal) (left []Move, err error) {
	for _, p := range done {
		back, backErr := moveTogether([]Move{{OriginalPath: p.dst, MovedPath: p.src}}, nil)
		if backErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to move %s back: %w", p.dst, backErr))
			left = append(left, Move{OriginalPath: p.src, MovedPath: p.dst})
			continue
		}
		if back[0].MovedPath != p.src {
			err = errors.Join(err, fmt.Errorf("%s is now %s because its name was taken", p.src, back[0].MovedPath))
		}
		if journal != nil {
			if forgetErr := journal.ForgetMove(p.recordID); forgetErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to clear move record: %w", forgetErr))
			}
		}
	}
	return left, err
}

// move puts src at the reserved name dst. On error src is still in place, unless
// the error says that dst was kept.
func (p *pendingMove) move(journal MoveJournal) (err error) {
	recorded := false
	defer func() {
		if err == nil {
			return
		}
		// dst is only our own reservation or an unfinished copy as long as src is
		// still there. Otherwise dst could be the last copy, so keep it and its record.
		if _, statErr := os.Lstat(p.src); statErr != nil {
			err = errors.Join(err, fmt.Errorf("kept %s because the source is not readable: %w", p.dst, statErr))
			return
		}
		if removeErr := os.Remove(p.dst); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove unfinished file: %w", removeErr))
		}
		if recorded {
			if forgetErr := journal.ForgetMove(p.recordID); forgetErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to clear move record: %w", forgetErr))
			}
		}
	}()

	if journal != nil {
		if p.recordID, err = journal.RecordMove(p.src, p.dst, p.info.Size()); err != nil {
			return fmt.Errorf("failed to record move: %w", err)
		}
		recorded = true
	}

	renameErr := renameFile(p.src, p.dst)
	if renameErr == nil || movedDespiteError(p.src, p.dst, p.info) {
		if logger.Log != nil {
			logger.Log.Debug("dedupe: moved file", "from", p.src, "to", p.dst)
		}
		return nil
	}

	// Rename cannot cross file systems, so fall back to copy and delete.
	if logger.Log != nil {
		logger.Log.Debug("dedupe: rename failed, copying instead", "from", p.src, "to", p.dst, "error", renameErr)
	}
	if err = copyFile(p.src, p.dst); err != nil {
		return fmt.Errorf("failed to copy after rename failed (%w): %w", renameErr, err)
	}
	if err = os.Chtimes(p.dst, p.info.ModTime(), p.info.ModTime()); err != nil {
		return fmt.Errorf("failed to preserve modification time: %w", err)
	}
	if err = removeSource(p.src); err != nil && !movedDespiteError(p.src, p.dst, p.info) {
		return fmt.Errorf("failed to remove original post-copy: %w", err)
	}
	return nil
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

// reserveNames creates an empty file at every wanted path and returns the paths.
// If any name is taken, all of them get the same number (photo_1.jpg and
// photo_1.cr3), because files of one shot are matched by name.
func reserveNames(wanted []string) ([]string, error) {
	for i := range maxNameAttempts {
		names, err := reserveExact(wanted, i)
		if err == nil {
			return names, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("failed to find a free name for %s", strings.Join(wanted, " and "))
}

// reserveExact reserves every wanted path with the given number, or none. Zero
// means no number. The error is os.ErrExist only if a name is taken.
func reserveExact(wanted []string, number int) ([]string, error) {
	reserved := make([]string, 0, len(wanted))
	for _, path := range wanted {
		if number > 0 {
			ext := filepath.Ext(path)
			path = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(path, ext), number, ext)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			reserved = append(reserved, path)
			err = f.Close()
		}
		if err != nil {
			err = fmt.Errorf("failed to reserve %s: %w", path, err)
			if removeErr := removeAll(reserved); removeErr != nil {
				// Do not wrap err: trying more names would leave more files behind.
				return nil, fmt.Errorf("%v: %w", err, removeErr) //nolint:errorlint // see above
			}
			return nil, err
		}
	}
	return reserved, nil
}

// removeAll deletes reservations that were never used.
func removeAll(reserved []string) error {
	var err error
	for _, path := range reserved {
		if removeErr := os.Remove(path); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove unused file: %w", removeErr))
		}
	}
	return err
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
