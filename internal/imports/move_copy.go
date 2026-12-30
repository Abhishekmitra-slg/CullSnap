package imports

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const chunkSize = 1 << 20

// tree lists what is below a folder, with paths relative to it.
type tree struct {
	dirs  []string // parents come before their children, and "." is first
	files []string
	other []string // links and special files
}

func readTree(root string) (tree, error) {
	var t tree
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		switch {
		case entry.Type().IsDir():
			t.dirs = append(t.dirs, rel)
		case IsFile(path, entry.Type()):
			t.files = append(t.files, rel)
		default:
			t.other = append(t.other, rel)
		}
		return nil
	})
	return t, err
}

// copyFolder copies the source into a hidden folder, verifies the copy and
// publishes it. The source is not changed.
func (r *run) copyFolder(row Move, size int64) {
	free, err := r.ops.freeSpace(filepath.Dir(row.TargetDir))
	if err != nil {
		r.res.problem("Cannot check the free space for %s: %v", row.SourceDir, err)
		r.finish(row)
		return
	}
	if need := uint64(size) + spareBytes; free < need { //nolint:gosec // a file size is not negative
		r.res.problem("Not enough space to move %s: %d MB are needed and %d MB are free.", row.SourceDir, need>>20, free>>20)
		r.finish(row)
		return
	}

	err = r.copyAndCompare(row)
	if err == nil {
		if err = r.Journal.MarkCopied(row.ID); err != nil && r.stateOf(row.ID) == StateCopied {
			err = nil
		}
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			r.res.problem("Cannot copy %s: %v", row.SourceDir, err)
		}
		if r.stateOf(row.ID) == StatePlanned && r.discardHidden(&row) {
			r.finish(row)
		}
		return
	}
	row.State = StateCopied
	r.publish(row)
}

func (r *run) copyAndCompare(row Move) error {
	source, hidden := row.SourceDir, hiddenPath(row)
	t, err := readTree(source)
	if err != nil {
		return err
	}
	// The source may be read-only, so permissions of folders are set afterwards.
	for _, rel := range t.dirs {
		if err := r.ops.mkdir(filepath.Join(hidden, rel), 0o700); err != nil {
			return err
		}
	}
	for _, rel := range t.files {
		if err := r.copyFile(filepath.Join(source, rel), filepath.Join(hidden, rel)); err != nil {
			return err
		}
	}

	// Read the source again, so that a file added or changed meanwhile is noticed.
	if t, err = readTree(source); err != nil {
		return err
	}
	for _, rel := range t.files {
		same, err := r.equal(filepath.Join(source, rel), filepath.Join(hidden, rel), r.addProgress)
		if err != nil {
			return err
		}
		if !same {
			return fmt.Errorf("the copy of %s differs from it; it may have changed during the copy", rel)
		}
	}

	for _, rel := range slices.Backward(t.dirs) {
		copied := filepath.Join(hidden, rel)
		if info, err := os.Lstat(filepath.Join(source, rel)); err == nil {
			if err := r.ops.chtimes(copied, info.ModTime(), info.ModTime()); err != nil {
				logger.Log.Debug("imports: folder time not kept", "path", copied, "error", err)
			}
			// The owner keeps full access, to be able to remove the copy.
			if err := r.ops.chmod(copied, info.Mode().Perm()|0o700); err != nil {
				logger.Log.Debug("imports: folder permissions not kept", "path", copied, "error", err)
			}
		}
		if err := r.ops.syncDir(copied); err != nil {
			return err
		}
	}
	return r.ops.syncDir(filepath.Dir(hidden))
}

func (r *run) addProgress(n int) {
	r.done = min(r.done+int64(n), r.total)
	if r.progress != nil {
		r.progress(r.done/2, r.total/2)
	}
}

func (r *run) copyFile(source, target string) (err error) {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !IsFile(source, info.Mode()) {
		return fmt.Errorf("%s is no longer a file", source)
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only
	out, err := r.ops.create(target)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, out.Close())
		}
	}()

	buffer := make([]byte, chunkSize)
	for {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		n, readErr := in.Read(buffer)
		if n > 0 {
			if _, err := out.Write(buffer[:n]); err != nil {
				return err
			}
			r.addProgress(n)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	closed = true
	if err := out.Close(); err != nil {
		return err
	}
	if err := r.ops.chtimes(target, info.ModTime(), info.ModTime()); err != nil {
		return fmt.Errorf("keep the time of %s: %w", source, err)
	}
	// This comes after the time, which Windows cannot set on a read-only file.
	// Some file systems have no permissions.
	if err := r.ops.chmod(target, info.Mode().Perm()); err != nil {
		logger.Log.Debug("imports: permissions not kept", "path", target, "error", err)
	}
	return nil
}

// equal reports whether both are files, not one and the same, with the
// same content.
func (r *run) equal(source, target string, read func(int)) (bool, error) {
	first, err := os.Lstat(source)
	if err != nil {
		return false, err
	}
	second, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// The same file under two names has no copy to fall back on.
	if !IsFile(source, first.Mode()) || !IsFile(target, second.Mode()) || os.SameFile(first, second) || first.Size() != second.Size() {
		return false, nil
	}
	a, err := os.Open(source)
	if err != nil {
		return false, err
	}
	defer func() { _ = a.Close() }() // read-only
	b, err := os.Open(target)
	if err != nil {
		return false, err
	}
	defer func() { _ = b.Close() }() // read-only

	left, right := make([]byte, chunkSize), make([]byte, chunkSize)
	for {
		if err := r.ctx.Err(); err != nil {
			return false, err
		}
		n, errA := io.ReadFull(a, left)
		m, errB := io.ReadFull(b, right)
		if !bytes.Equal(left[:n], right[:m]) {
			return false, nil
		}
		if read != nil {
			read(n)
		}
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		if errA != nil && !endA {
			return false, errA
		}
		if errB != nil && !endB {
			return false, errB
		}
		if endA || endB {
			return endA && endB, nil
		}
	}
}

// discardHidden removes an unfinished copy of a planned move. It reports whether
// the move can continue.
//
// This is the only place that deletes a folder with its content, and only one
// with the name of our own copy, while the source folder exists. A copy that
// holds more than the source does is kept: the system may have emptied part of
// the cache since it was made. The move then gets a new row, and so a new name.
func (r *run) discardHidden(row *Move) bool {
	hidden := hiddenPath(*row)
	if found, err := isFolder(hidden); err != nil || !found {
		if err != nil {
			r.res.problem("Cannot use %s: %v", hidden, err)
		}
		return err == nil
	}
	if source, err := isFolder(row.SourceDir); err != nil || !source || row.State != StatePlanned {
		return false
	}
	covered, err := coveredBy(hidden, row.SourceDir)
	if err != nil {
		r.res.problem("Cannot check the unfinished copy %s: %v", hidden, err)
		return false
	}
	if covered {
		logger.Log.Debug("imports: removing unfinished copy", "path", hidden)
		if err := r.ops.removeAll(hidden); err != nil {
			r.res.problem("Cannot remove the unfinished copy %s: %v", hidden, err)
			return false
		}
		return true
	}

	r.res.problem("%s holds files that are no longer in %s, so it was kept.", hidden, row.SourceDir)
	if err := r.Journal.Finish(row.ID); err != nil {
		logger.Log.Error("imports: failed to replace row", "id", row.ID, "error", err)
		return false
	}
	id, err := r.Journal.Plan(row.SourceDir, row.TargetDir)
	if err != nil {
		logger.Log.Error("imports: failed to replace row", "source", row.SourceDir, "error", err)
		return false
	}
	row.ID = id
	return true
}

// coveredBy reports whether every file below copy has a file at the same place
// below source that is at least as long. A copy with anything but files and
// folders is not covered: we never made that, so it cannot be judged.
func coveredBy(copied, source string) (bool, error) {
	t, err := readTree(copied)
	if err != nil {
		return false, err
	}
	if len(t.other) > 0 {
		logger.Log.Warn("imports: unfinished copy holds links or special files", "path", copied, "found", t.other)
		return false, nil
	}
	for _, rel := range t.files {
		mine, err := os.Lstat(filepath.Join(copied, rel))
		if err != nil {
			return false, err
		}
		original, err := os.Lstat(filepath.Join(source, rel))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !IsFile(filepath.Join(source, rel), original.Mode()) || original.Size() < mine.Size() {
			return false, nil
		}
	}
	return true, nil
}

// ClearSources removes the originals of the folders that were copied and whose
// paths are saved: each file only right after it was compared with its copy.
func (m *Mover) ClearSources(ctx context.Context) (Result, error) {
	unlock, err := lockFile(m.LockPath)
	if err != nil {
		return Result{}, err
	}
	defer unlock()

	rows, err := m.Journal.Pending()
	if err != nil {
		return Result{}, fmt.Errorf("read the unfinished moves: %w", err)
	}
	r := &run{Mover: m, ctx: ctx}
	rows = slices.DeleteFunc(rows, func(row Move) bool { return row.State != StateRecorded })
	if len(rows) > 0 {
		if err := r.useRoot(); err != nil {
			return r.res, err
		}
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return r.res, ctx.Err()
		}
		r.clearSource(row)
	}
	if ctx.Err() != nil {
		return r.res, ctx.Err()
	}
	r.replaceRoots()
	return r.res, nil
}

func (r *run) clearSource(row Move) {
	source, err := isFolder(row.SourceDir)
	if err != nil {
		r.res.problem("Cannot remove the old folder %s: %v", row.SourceDir, err)
		return
	}
	if !r.parentExists(row) {
		return
	}
	if !source {
		r.finish(row)
		return
	}
	if target, err := isFolder(row.TargetDir); err != nil || !target || sameFolder(row.SourceDir, row.TargetDir) {
		r.res.problem("%s was kept, because its copy %s is not there.", row.SourceDir, row.TargetDir)
		return
	}
	t, err := readTree(row.SourceDir)
	if err != nil {
		r.res.problem("Cannot read %s: %v", row.SourceDir, err)
		return
	}
	if err := r.ops.syncDir(filepath.Dir(row.TargetDir)); err != nil {
		r.res.problem("%s was kept: %v", row.SourceDir, err)
		return
	}

	left := slices.Clone(t.other)
	failed := false
	for _, rel := range t.files {
		if r.ctx.Err() != nil {
			return
		}
		path := filepath.Join(row.SourceDir, rel)
		same, err := r.equal(path, filepath.Join(row.TargetDir, rel), nil)
		if err == nil && same {
			err = r.ops.remove(path)
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		if err != nil {
			logger.Log.Warn("imports: original kept", "path", path, "error", err)
			failed = true
		}
		if err != nil || !same {
			left = append(left, rel)
		}
	}
	for _, rel := range slices.Backward(t.dirs) {
		// Only removes an empty folder.
		if err := r.ops.remove(filepath.Join(row.SourceDir, rel)); err != nil {
			logger.Log.Debug("imports: old folder kept", "path", filepath.Join(row.SourceDir, rel), "reason", err)
		}
	}
	if len(left) > 0 {
		logger.Log.Warn("imports: files left in old folder", "dir", row.SourceDir, "files", left)
		shown := left[:min(len(left), 3)]
		r.res.problem("%d files or links were left in %s (%s).", len(left), row.SourceDir, strings.Join(shown, ", "))
	}
	// After an error the next start tries again.
	if !failed {
		r.finish(row)
	}
}
