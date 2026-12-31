// Package filemove moves the files of a shot into a subfolder of their own folder
// and back. It never replaces a file, the files of one shot move together or not at
// all, and every move is recorded before it happens, so that it can be undone.
package filemove

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// maxNameAttempts bounds the search for a free file name.
const maxNameAttempts = 100000

// Names of the temporary files that hold an unfinished copy, and the age at which one
// must be a leftover from a crash. The name includes the start time, because the
// modification time becomes that of the photo.
const (
	tempFilePrefix = ".cullsnap-"
	tempFileSuffix = ".tmp"
	staleCopyAge   = time.Hour
)

// Tests replace these to simulate file systems that report misleading errors.
var (
	renameFile    = os.Rename
	removeSource  = os.Remove
	removeCreated = os.Remove
)

// IsFolder reports whether a folder name refers to folder. The comparison ignores
// case because macOS and Windows file systems usually do: there, "Duplicates" and
// "duplicates" are the same folder.
func IsFolder(name, folder string) bool {
	return strings.EqualFold(name, folder)
}

// Journal persists moves so that they can be undone, even after a restart.
type Journal interface {
	// RecordMove is called before the file moves, so that a crash can never
	// leave a moved file without a record. An error stops the move.
	RecordMove(originalPath, movedPath string, size int64) (int64, error)
	// ForgetMove removes a record whose move did not happen.
	ForgetMove(id int64) error
}

// NameKeeper is a Journal that knows names which are not free although no file
// has them. A numbered name is not one of those.
type NameKeeper interface {
	Taken(path string) (bool, error)
}

// Move describes one completed move.
type Move struct {
	OriginalPath string
	MovedPath    string
}

// Together moves the files of one shot into the subfolder named folder of their own
// folder. It never replaces a file: if a name is taken, all files of the shot get
// the same number, so that a RAW and its JPEG still match.
//
// The files move together or not at all. If one fails, the others go back. The
// returned moves are the files that are at a new place when it returns; on error
// that is normally none. A nil journal makes the move without recording it.
func Together(files []string, folder string, journal Journal) ([]Move, error) {
	// A path instead of a name would move the files somewhere else.
	if folder == "." || folder == ".." || folder != filepath.Base(folder) {
		return nil, fmt.Errorf("failed to move into %q: not a folder name", folder)
	}
	requests := make([]Move, 0, len(files))
	for _, path := range files {
		dir := filepath.Dir(path)
		if IsFolder(filepath.Base(dir), folder) {
			return nil, fmt.Errorf("failed to move %s: it is already in a %s folder", path, folder)
		}
		// Check the source first so a bad path does not leave an empty folder behind.
		if _, err := os.Lstat(path); err != nil {
			return nil, fmt.Errorf("failed to inspect file: %w", err)
		}
		requests = append(requests, Move{
			OriginalPath: path,
			MovedPath:    filepath.Join(dir, folder, filepath.Base(path)),
		})
	}
	for _, request := range requests {
		if err := os.MkdirAll(filepath.Dir(request.MovedPath), 0o755); err != nil {
			return nil, fmt.Errorf("failed to create %s folder: %w", folder, err)
		}
	}
	return moveTogether(requests, journal, false)
}

// All moves the given shots one by one, each as a list of its files. It returns
// every completed move even when it is cancelled or some shots fail, so callers can
// report and undo exactly what happened. Cancelling never splits a shot. A
// cancellation is the last error in the slice. progress may be nil.
func All(ctx context.Context, shots [][]string, folder string, journal Journal, progress func(current, total int)) ([]Move, []error) {
	var moves []Move
	var errs []error
	for i, files := range shots {
		if err := ctx.Err(); err != nil {
			return moves, append(errs, err)
		}
		moved, err := Together(files, folder, journal)
		moves = append(moves, moved...)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to move %s: %w", strings.Join(files, " and "), err))
		}
		if progress != nil {
			progress(i+1, len(shots))
		}
	}
	return moves, errs
}

// Restore moves the files of one shot from the subfolder named folder back to their
// original paths, together or not at all. In the result, MovedPath is where a file
// came from and OriginalPath is where it is now. If another file has an original
// name by now, all files of the shot are restored under the same numbered name
// instead.
//
// The journal is told the final name of every file before the first one moves, with
// the file's current path as the original path. After a crash, the caller can then
// continue with the same names. A nil journal restores without recording.
func Restore(files []Move, folder string, journal Journal) ([]Move, error) {
	requests := make([]Move, 0, len(files))
	for _, file := range files {
		requests = append(requests, Move{OriginalPath: file.MovedPath, MovedPath: file.OriginalPath})
	}
	moves, err := moveTogether(requests, journal, true)

	restored := make([]Move, 0, len(moves))
	for _, move := range moves {
		restored = append(restored, Move{OriginalPath: move.MovedPath, MovedPath: move.OriginalPath})
		removeEmptyFolder(filepath.Dir(move.OriginalPath), folder)
	}
	return restored, err
}

// removeEmptyFolder tidies up after an undo. os.Remove only deletes empty
// folders, so remaining files are safe. It would also delete a link to a folder
// that still has photos in it, so a folder that the user linked is left alone.
func removeEmptyFolder(dir, folder string) {
	if !IsFolder(filepath.Base(dir), folder) {
		return
	}
	info, err := os.Lstat(dir)
	if err == nil && info.IsDir() {
		err = os.Remove(dir)
	}
	if err != nil && logger.Log != nil {
		logger.Log.Debug("filemove: folder kept", "path", dir, "reason", err)
	}
}

// Place moves finished files from their OriginalPath to their MovedPath, which may
// be in any folder, together or not at all. Like Together it never replaces a file:
// if a name is taken, all of them get the same number. The result says where each
// file is. Nothing is recorded, so it is meant for files that can be made again,
// such as the copies of an export.
func Place(files []Move) ([]Move, error) {
	return moveTogether(files, nil, false)
}

// pendingMove is a move whose target name is reserved.
type pendingMove struct {
	src, dst string
	info     os.FileInfo
	copied   os.FileInfo // our copy at dst, once one was made
	recordID int64
	recorded bool
	// unfinished means that something is still at dst after a rollback, so the record
	// has to stay.
	unfinished bool
}

// moveTogether moves every request, or none of them. MovedPath is the wanted name
// and can change to a numbered one. The returned moves are the files that are at a
// new place, which on error is only a file that could not be moved back.
//
// os.Rename silently replaces its target, and checking for the target first would
// leave a race. Instead names are reserved with an exclusive create, and only those
// reservations are ever replaced. Hard links would also work, but the exFAT format
// used by most memory cards does not support them.
func moveTogether(requests []Move, journal Journal, restoring bool) ([]Move, error) {
	pending := make([]*pendingMove, 0, len(requests))
	for _, request := range requests {
		info, err := identify(request.OriginalPath)
		if err != nil {
			return nil, fmt.Errorf("failed to inspect source: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("failed to move %s: not a regular file", request.OriginalPath)
		}
		pending = append(pending, &pendingMove{src: request.OriginalPath, info: info})
	}

	keeper, _ := journal.(NameKeeper)
	names, err := reserveNames(requests, keeper)
	if err != nil {
		return nil, err
	}
	for i, name := range names {
		pending[i].dst = name
	}

	// Record all files before the first one moves. After a crash halfway, undo then
	// knows about every file of the photo.
	for _, p := range pending {
		if err = p.record(journal); err != nil {
			left, rollBackErr := rollBack(pending, 0, journal, restoring)
			return left, errors.Join(err, rollBackErr)
		}
	}

	for i, p := range pending {
		if moveErr := p.move(); moveErr != nil {
			left, rollBackErr := rollBack(pending, i, journal, restoring)
			return left, errors.Join(moveErr, rollBackErr)
		}
	}

	moves := make([]Move, 0, len(pending))
	for _, p := range pending {
		moves = append(moves, Move{OriginalPath: p.src, MovedPath: p.dst})
	}
	return moves, nil
}

// rollBack undoes a photo's move after one of its files failed: the files before
// failed have moved already. It returns the files that could not go back.
//
// Records are only dropped once every file is in place. A crash before that must not
// leave a photo of which only some files have a record.
func rollBack(pending []*pendingMove, failed int, journal Journal, restoring bool) ([]Move, error) {
	left, backErr := moveBack(pending[:failed])
	kept, err := cancelMoves(pending[failed:])
	left = append(left, kept...)
	err = errors.Join(backErr, err)
	if restoring && len(left) > 0 {
		// The next undo needs the recorded names, so that the rest of the photo gets
		// the same name as the file that is already back.
		return left, err
	}
	for _, p := range pending {
		if !p.unfinished {
			err = errors.Join(err, p.forget(journal))
		}
	}
	return left, err
}

// moveBack undoes completed moves. It returns the files that could not go back.
func moveBack(done []*pendingMove) (left []Move, err error) {
	for _, p := range done {
		back, backErr := moveTogether([]Move{{OriginalPath: p.dst, MovedPath: p.src}}, nil, false)
		if backErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to move %s back: %w", p.dst, backErr))
			left = append(left, Move{OriginalPath: p.src, MovedPath: p.dst})
			p.unfinished = true
			continue
		}
		if back[0].MovedPath != p.src {
			err = errors.Join(err, fmt.Errorf("%s is now %s because its name was taken", p.src, back[0].MovedPath))
		}
	}
	return left, err
}

// cancelMoves cleans up after moves that failed or never started. It returns the
// files whose only readable copy is at the new place.
//
// It only deletes what this move wrote: the reservation, or a spare copy. Another
// program can replace either of them at any time, and that file is not ours.
func cancelMoves(pending []*pendingMove) (left []Move, err error) {
	for _, p := range pending {
		reserved := IsReservation(p.dst, p.src)
		if !reserved {
			// dst may hold photo data. It is a spare copy only while src is still there.
			if _, statErr := os.Lstat(p.src); statErr != nil {
				err = errors.Join(err, fmt.Errorf("kept %s because the source is not readable: %w", p.dst, statErr))
				if _, dstErr := os.Lstat(p.dst); dstErr == nil {
					left = append(left, Move{OriginalPath: p.src, MovedPath: p.dst})
				}
				p.unfinished = true
				continue
			}
		}
		if reserved || p.ownsCopy() {
			if removeErr := removeWhileOurs(p.dst, func() bool { return IsReservation(p.dst, p.src) || p.ownsCopy() }); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("failed to remove unused file: %w", removeErr))
				p.unfinished = true
			}
		} else if logger.Log != nil {
			logger.Log.Warn("filemove: target is not ours, left alone", "path", p.dst)
		}
	}
	return left, err
}

func (p *pendingMove) record(journal Journal) error {
	if journal == nil {
		return nil
	}
	id, err := journal.RecordMove(p.src, p.dst, p.info.Size())
	if err != nil {
		return fmt.Errorf("failed to record move: %w", err)
	}
	p.recordID, p.recorded = id, true
	return nil
}

func (p *pendingMove) forget(journal Journal) error {
	if !p.recorded {
		return nil
	}
	if err := journal.ForgetMove(p.recordID); err != nil {
		return fmt.Errorf("failed to clear move record: %w", err)
	}
	p.recorded = false
	return nil
}

// ownsCopy reports whether dst is still the copy that this move made.
func (p *pendingMove) ownsCopy() bool {
	if p.copied == nil {
		return false
	}
	current, err := os.Lstat(p.dst)
	return err == nil && os.SameFile(p.copied, current) &&
		current.Size() == p.copied.Size() && current.ModTime().Equal(p.copied.ModTime())
}

// move puts src at the reserved name dst. It leaves the cleanup after an error to
// cancelMoves. dst is always either the reservation or a complete file.
func (p *pendingMove) move() error {
	renameErr := retryWhileBusy(func() error { return replaceReservation(renameFile, p.src, p.dst, p.src) })
	if renameErr == nil || movedDespiteError(p.src, p.dst, p.info) {
		if logger.Log != nil {
			logger.Log.Debug("filemove: moved file", "from", p.src, "to", p.dst)
		}
		return nil
	}

	if errors.Is(renameErr, errNotReserved) {
		return fmt.Errorf("failed to move %s: %w", p.src, renameErr)
	}

	// Rename cannot cross file systems, so fall back to copy and delete.
	if logger.Log != nil {
		logger.Log.Debug("filemove: rename failed, copying instead", "from", p.src, "to", p.dst, "error", renameErr)
	}
	copied, err := copyInto(p.src, p.dst, p.info)
	if err != nil {
		return fmt.Errorf("failed to copy after rename failed (%w): %w", renameErr, err)
	}
	p.copied = copied
	// Never delete the original unless a complete copy is in place.
	if copied.Size() != p.info.Size() {
		return fmt.Errorf("failed to copy %s: it changed while it was copied", p.src)
	}
	if err := removeCopied(p.src, p.info); err != nil && !movedDespiteError(p.src, p.dst, p.info) {
		return fmt.Errorf("failed to remove original post-copy: %w", err)
	}
	return nil
}

// errNotReserved means that another program wrote to a name that we had reserved.
var errNotReserved = errors.New("another program changed the target")

// replaceReservation renames from to dst if dst is still reserved for src. Every
// attempt checks this again, because time passes between retries.
func replaceReservation(rename func(from, to string) error, from, dst, src string) error {
	if !IsReservation(dst, src) {
		return fmt.Errorf("failed to use %s: %w", dst, errNotReserved)
	}
	return rename(from, dst)
}

// CreateTemporary creates a hidden file in dir for content that is not complete
// yet. SweepTemporaryCopies removes one that a crash leaves behind.
func CreateTemporary(dir string) (*os.File, error) {
	tmp, err := os.CreateTemp(dir, fmt.Sprintf("%s%d-*%s", tempFilePrefix, time.Now().Unix(), tempFileSuffix))
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary file: %w", err)
	}
	return tmp, nil
}

// copyInto copies src over the reservation dst. It copies to a temporary file next
// to dst first, so that a crash never leaves half a photo under a photo's name. It
// returns the identity of the new file.
func copyInto(src, dst string, info os.FileInfo) (copied os.FileInfo, err error) {
	tmp, err := CreateTemporary(filepath.Dir(dst))
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer func() {
		if err != nil {
			if removeErr := retryWhileBusy(func() error { return os.Remove(tmpPath) }); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("failed to remove temporary file: %w", removeErr))
			}
		}
	}()
	if err = tmp.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temporary file: %w", err)
	}
	if err := copyFile(src, tmpPath); err != nil {
		return nil, err
	}
	if err = os.Chtimes(tmpPath, info.ModTime(), info.ModTime()); err != nil {
		return nil, fmt.Errorf("failed to preserve modification time: %w", err)
	}
	// This comes after the time, which Windows cannot set on a read-only file. Some
	// file systems have no permissions, and that must not stop the move.
	if chmodErr := os.Chmod(tmpPath, info.Mode().Perm()); chmodErr != nil && logger.Log != nil {
		logger.Log.Debug("filemove: permissions not preserved", "path", dst, "error", chmodErr)
	}
	// Copying can take long enough for another program to use the name.
	err = retryWhileBusy(func() error { return replaceReservation(os.Rename, tmpPath, dst, src) })
	if err != nil {
		return nil, fmt.Errorf("failed to finish copy: %w", err)
	}
	copied, err = identify(dst)
	if err != nil {
		return nil, fmt.Errorf("failed to check copy: %w", err)
	}
	return copied, nil
}

// identify returns the info of a file in a form that os.SameFile can still compare
// after the path changed. Windows otherwise looks up the identity by path, and only
// on the first comparison.
func identify(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err == nil {
		os.SameFile(info, info)
	}
	return info, err
}

// SweepTemporaryCopies removes copies in dir that a crash left unfinished. Recent
// ones stay, because another running CullSnap could still be writing them.
func SweepTemporaryCopies(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("failed to look for unfinished copies: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, tempFilePrefix) || !strings.HasSuffix(name, tempFileSuffix) {
			continue
		}
		started, _, _ := strings.Cut(strings.TrimPrefix(name, tempFilePrefix), "-")
		seconds, parseErr := strconv.ParseInt(started, 10, 64)
		if parseErr != nil || time.Since(time.Unix(seconds, 0)) < staleCopyAge {
			continue
		}
		if removeErr := os.Remove(filepath.Join(dir, name)); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove unfinished copy: %w", removeErr))
		} else if logger.Log != nil {
			logger.Log.Debug("filemove: removed unfinished copy", "dir", dir, "name", name)
		}
	}
	return err
}

// movedDespiteError reports whether dst holds the complete file and src is gone,
// even though the file system returned an error. Network drives can do that when
// the reply to a successful request is lost. dst is then the only copy.
func movedDespiteError(src, dst string, original os.FileInfo) bool {
	moved, err := os.Lstat(dst)
	if err != nil || IsReservation(dst, src) {
		return false
	}
	if os.SameFile(original, moved) {
		return true
	}
	_, err = os.Lstat(src)
	return errors.Is(err, os.ErrNotExist) && moved.Size() == original.Size()
}

// reservationText is the content of the file that holds a name until src moves
// there. Naming src tells our own leftovers from a crash apart from user files. It
// also makes reusing one safe: whoever wrote it wanted to put the same file there.
func reservationText(src string) string {
	return "CullSnap reserved this name for " + src + "\n"
}

// IsReservation reports whether path is still the reservation for src, which holds
// no photo data.
func IsReservation(path, src string) bool {
	text := reservationText(src)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(text)) {
		return false
	}
	var content []byte
	err = retryWhileBusy(func() (readErr error) {
		content, readErr = os.ReadFile(path)
		return readErr
	})
	return err == nil && string(content) == text
}

// removeWhileOurs deletes a file that this package created and no longer needs. The
// program that keeps the file busy could also replace it, so every attempt checks
// again whether it is still ours. If not, there is nothing left to delete.
func removeWhileOurs(path string, isOurs func() bool) error {
	return retryWhileBusy(func() error {
		if !isOurs() {
			return nil
		}
		return removeCreated(path)
	})
}

// removeCopied deletes the source after it was copied. Every attempt checks that the
// file is still the one that was copied, so that a newer version is never lost.
func removeCopied(src string, copied os.FileInfo) error {
	return retryWhileBusy(func() error {
		current, err := os.Lstat(src)
		if err != nil {
			return err
		}
		if current.Size() != copied.Size() || !current.ModTime().Equal(copied.ModTime()) {
			return fmt.Errorf("%s changed while it was copied", src)
		}
		return removeSource(src)
	})
}

// DiscardUnfinished removes the reservation that a crash left at movedPath before
// the photo at originalPath moved, and the subfolder named folder if that was all it
// held. It reports whether there was a reservation.
func DiscardUnfinished(movedPath, originalPath, folder string) (bool, error) {
	if !IsReservation(movedPath, originalPath) {
		return false, nil
	}
	if err := removeWhileOurs(movedPath, func() bool { return IsReservation(movedPath, originalPath) }); err != nil {
		return true, fmt.Errorf("failed to remove unused file: %w", err)
	}
	removeEmptyFolder(filepath.Dir(movedPath), folder)
	return true, nil
}

// reserveNames reserves the MovedPath of every request and returns the names. If
// any name is taken, all of them get the same number (photo_1.jpg and photo_1.cr3),
// because files of one shot are matched by name.
func reserveNames(requests []Move, keeper NameKeeper) ([]string, error) {
	for i := range maxNameAttempts {
		names, err := reserveExact(requests, i, keeper)
		if err == nil {
			return names, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("failed to find a free name for %s", requests[0].MovedPath)
}

// reserveExact reserves every name with the given number, or none. Zero means no
// number. The error is os.ErrExist only if a name is taken.
func reserveExact(requests []Move, number int, keeper NameKeeper) ([]string, error) {
	names := make([]string, 0, len(requests))
	for _, request := range requests {
		name := request.MovedPath
		if number > 0 {
			stem, ext := raw.SplitShotPath(name)
			name = fmt.Sprintf("%s_%d%s", stem, number, ext)
		}
		err := error(nil)
		// The wanted name itself is never asked about: it is this file's own.
		if number > 0 && keeper != nil {
			var taken bool
			if taken, err = keeper.Taken(name); err == nil && taken {
				err = os.ErrExist
			}
		}
		if err == nil {
			err = reserve(name, request.OriginalPath)
		}
		if err != nil {
			if errors.Is(err, os.ErrExist) && sameAsOneOf(name, names) {
				// A number would not help: both names get it. This happens when two names
				// differ only in case and the drive ignores case.
				err = fmt.Errorf("two files of one shot would get the name %s", filepath.Base(name))
			}
			err = fmt.Errorf("failed to reserve %s: %w", name, err)
			for j, reserved := range names {
				if !IsReservation(reserved, requests[j].OriginalPath) {
					continue
				}
				if removeErr := removeWhileOurs(reserved, func() bool { return IsReservation(reserved, requests[j].OriginalPath) }); removeErr != nil {
					// Do not wrap err: trying more names would leave more files behind.
					return nil, fmt.Errorf("%v: failed to remove unused file: %w", err, removeErr) //nolint:errorlint // see above
				}
			}
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// Reserve takes a name that no file has, for a file that is written elsewhere and
// renamed over it. IsReservation tells the holder of the name from a file with
// content. The error is os.ErrExist if the name is taken.
func Reserve(path, src string) error {
	return reserve(path, src)
}

// IsPartialReservation reports whether path holds no more than the start of the
// reservation for src, as a crash while it was written can leave it. An empty
// file counts, so the caller has to know that the name is its own to take.
func IsPartialReservation(path, src string) bool {
	text := reservationText(src)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(len(text)) {
		return false
	}
	content, err := os.ReadFile(path)
	// A power cut can also leave the length with nothing but zeros.
	written := strings.TrimRight(string(content), "\x00")
	return err == nil && strings.HasPrefix(text, written)
}

// sameAsOneOf reports whether path is one of the files in others.
func sameAsOneOf(path string, others []string) bool {
	info, err := identify(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(others, func(other string) bool {
		otherInfo, err := identify(other)
		return err == nil && os.SameFile(info, otherInfo)
	})
}

// reserve creates the reservation of path for src, or takes over one that a crash
// left behind. The error is os.ErrExist if any other file has the name.
func reserve(path, src string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) && IsReservation(path, src) {
			return nil
		}
		return err
	}
	_, err = f.WriteString(reservationText(src))
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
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
