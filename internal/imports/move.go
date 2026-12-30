package imports

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v3/disk"
)

// This file moves the device folders that earlier versions kept in the cache to
// the imports folder. The photos may be the only copies, so at every moment one
// complete copy of each file must exist: a folder is renamed, or copied and
// compared, and a source file is deleted only right after it was compared with
// its copy. Nothing else deletes a file, except an unfinished copy of our own.

// State says how far the move of one folder has got.
type State string

const (
	// StatePlanned means that the folder may or may not have been renamed, and
	// that a copy of it has not been verified.
	StatePlanned State = "planned"
	// StateCopied means that the hidden folder holds a verified copy.
	StateCopied State = "copied"
	// StateRecorded means that the stored paths point at the new folder.
	StateRecorded State = "recorded"
)

// Move is the saved state of the move of one folder.
type Move struct {
	ID        int64
	SourceDir string
	TargetDir string
	State     State
}

// Journal saves the state of the moves. Every change has to be durable when the
// method returns, because files are deleted on the strength of it.
type Journal interface {
	Pending() ([]Move, error)
	Plan(sourceDir, targetDir string) (int64, error)
	Retarget(id int64, targetDir string) error
	MarkCopied(id int64) error
	MarkPlanned(id int64) error
	// Commit points all stored paths at the new folder and sets StateRecorded,
	// in one transaction.
	Commit(id int64) error
	Finish(id int64) error
	// Mentions reports whether a stored value is exactly folder.
	Mentions(folder string) (bool, error)
	// Uses reports whether a stored value is folder or something below it.
	Uses(folder string) (bool, error)
	// ReplaceFolder changes the stored values that are exactly oldDir to newDir.
	ReplaceFolder(oldDir, newDir string) error
}

const (
	// HiddenPrefix starts the name of a folder that holds an unfinished copy.
	HiddenPrefix = ".cullsnap-moving-"
	spareBytes   = 500 << 20
	maxNames     = 1000
)

// ErrBusy means that another CullSnap is moving the folders.
var ErrBusy = errors.New("another CullSnap window is moving the imported photos")

// MovedFolder is a folder that has a new place.
type MovedFolder struct{ From, To string }

// WaitingFolder is a folder that can only be moved by copying it.
type WaitingFolder struct {
	Dir   string
	Files int
	Bytes int64
}

// Result reports what a run did.
type Result struct {
	Moved    []MovedFolder
	NeedCopy []WaitingFolder
	Problems []string
}

func (r *Result) problem(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	logger.Log.Warn("imports: move problem", "problem", text)
	r.Problems = append(r.Problems, text)
}

// copyTarget is a new file that a copy is written to.
type copyTarget interface {
	io.WriteCloser
	Sync() error
}

// fileOps are the calls that change the disk. Tests replace them.
type fileOps struct {
	rename    func(from, to string) error
	remove    func(path string) error
	removeAll func(path string) error
	mkdir     func(path string, perm fs.FileMode) error
	create    func(path string) (copyTarget, error)
	chtimes   func(path string, atime, mtime time.Time) error
	chmod     func(path string, mode fs.FileMode) error
	SyncDir   func(path string) error
	freeSpace func(path string) (uint64, error)
}

func osFileOps() fileOps {
	return fileOps{
		rename:    os.Rename,
		remove:    os.Remove,
		removeAll: os.RemoveAll,
		mkdir:     os.Mkdir,
		create: func(path string) (copyTarget, error) {
			return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		},
		chtimes: os.Chtimes,
		chmod:   os.Chmod,
		SyncDir: SyncDir,
		freeSpace: func(path string) (uint64, error) {
			usage, err := disk.Usage(path)
			if err != nil {
				return 0, err
			}
			return usage.Free, nil
		},
	}
}

// Mover moves the device folders in Sources into the imports folder.
type Mover struct {
	Journal Journal
	// Root returns the imports folder, ready for use. It is only called when
	// there is something to do. If it fails, nothing changes.
	Root func() (string, error)
	// Sources are the old folders that hold one folder per device.
	Sources  []string
	LockPath string
	// BeforeMove runs before a folder moves. An error leaves the folder where it is.
	BeforeMove func(dir string) error

	ops fileOps
}

// NewMover returns a Mover that works on the real disk.
func NewMover(journal Journal, root func() (string, error), sources []string, lockPath string, beforeMove func(string) error) *Mover {
	return &Mover{Journal: journal, Root: root, Sources: sources, LockPath: lockPath, BeforeMove: beforeMove, ops: osFileOps()}
}

// run is the state of one call.
type run struct {
	*Mover
	ctx    context.Context
	root   string
	byCopy bool
	res    Result

	progress    func(done, total int64)
	done, total int64 // bytes read, where each file is read twice
}

// MoveByRename continues interrupted moves and renames the folders that can be
// renamed. It copies no photo data and deletes no source file.
func (m *Mover) MoveByRename(ctx context.Context) (Result, error) {
	return m.move(ctx, false, nil)
}

// MoveByCopy moves the folders that are left, copying those that cannot be
// renamed. ClearSources removes the originals afterwards.
func (m *Mover) MoveByCopy(ctx context.Context, progress func(doneBytes, totalBytes int64)) (Result, error) {
	return m.move(ctx, true, progress)
}

func (m *Mover) move(ctx context.Context, byCopy bool, progress func(done, total int64)) (Result, error) {
	unlock, err := LockFile(m.LockPath)
	if err != nil {
		return Result{}, err
	}
	defer unlock()

	rows, err := m.Journal.Pending()
	if err != nil {
		return Result{}, fmt.Errorf("read the unfinished moves: %w", err)
	}
	r := &run{Mover: m, ctx: ctx, byCopy: byCopy, progress: progress}
	folders := r.newFolders(rows)
	logger.Log.Debug("imports: move", "byCopy", byCopy, "unfinished", len(rows), "folders", len(folders))
	if len(rows) == 0 && len(folders) == 0 {
		r.replaceRoots()
		return r.res, nil
	}
	if err := r.useRoot(); err != nil {
		return r.res, err
	}

	if byCopy {
		sources := slices.Clone(folders)
		for _, row := range rows {
			if row.State == StatePlanned {
				sources = append(sources, row.SourceDir)
			}
		}
		for _, dir := range sources {
			_, bytes, _ := measure(dir)
			r.total += 2 * bytes
		}
	}

	for _, row := range rows {
		if ctx.Err() != nil {
			return r.res, ctx.Err()
		}
		r.advance(row)
	}
	for _, dir := range folders {
		if ctx.Err() != nil {
			return r.res, ctx.Err()
		}
		r.start(dir)
	}
	if ctx.Err() != nil {
		return r.res, ctx.Err()
	}
	r.replaceRoots()
	return r.res, nil
}

func (r *run) useRoot() error {
	if r.root != "" {
		return nil
	}
	root, err := r.Root()
	if err != nil {
		return err
	}
	r.root = filepath.Clean(root)
	return nil
}

// sourceRoots returns the old imports folders that exist and are real folders.
func (m *Mover) sourceRoots() []string {
	var roots []string
	var infos []fs.FileInfo
	for _, dir := range m.Sources {
		if !filepath.IsAbs(dir) {
			continue
		}
		dir = filepath.Clean(dir)
		info, err := os.Lstat(dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logger.Log.Warn("imports: cannot check an old imports folder", "dir", dir, "error", err)
			}
			continue
		}
		if !info.IsDir() {
			logger.Log.Warn("imports: old imports folder is a link or a file, not moved", "dir", dir)
			continue
		}
		if slices.ContainsFunc(infos, func(other fs.FileInfo) bool { return os.SameFile(info, other) }) {
			continue
		}
		roots, infos = append(roots, dir), append(infos, info)
	}
	return roots
}

// deviceFolders returns the folders in an old imports folder that move.
func deviceFolders(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, entry := range entries {
		path := filepath.Join(root, entry.Name())
		switch {
		case !entry.Type().IsDir(): // includes links and Windows junctions
			logger.Log.Info("imports: not a folder, left where it is", "path", path, "type", entry.Type().String())
		case entry.Name() == earlierStaging || strings.HasPrefix(entry.Name(), HiddenPrefix):
			logger.Log.Debug("imports: folder left where it is", "path", path)
		default:
			folders = append(folders, path)
		}
	}
	return folders, nil
}

// newFolders returns the folders that have no row yet.
func (r *run) newFolders(rows []Move) []string {
	var folders []string
	for _, root := range r.sourceRoots() {
		found, err := deviceFolders(root)
		if err != nil {
			r.res.problem("Cannot read %s: %v", root, err)
			continue
		}
		for _, dir := range found {
			if !slices.ContainsFunc(rows, func(row Move) bool { return row.SourceDir == dir }) {
				folders = append(folders, dir)
			}
		}
	}
	return folders
}

// Waiting returns the folders that still have to be moved. root is the imports
// folder. It changes nothing.
func (m *Mover) Waiting(root string) ([]WaitingFolder, error) {
	rows, err := m.Journal.Pending()
	if err != nil {
		return nil, fmt.Errorf("read the unfinished moves: %w", err)
	}
	var waiting []WaitingFolder
	for _, sourceRoot := range m.sourceRoots() {
		if sameFolder(sourceRoot, root) {
			continue
		}
		folders, err := deviceFolders(sourceRoot)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", sourceRoot, err)
		}
		for _, dir := range folders {
			if slices.ContainsFunc(rows, func(row Move) bool { return row.SourceDir == dir && row.State == StateRecorded }) {
				continue
			}
			files, bytes, err := measure(dir)
			if err != nil {
				logger.Log.Warn("imports: cannot measure folder", "dir", dir, "error", err)
			}
			if files > 0 || err != nil {
				waiting = append(waiting, WaitingFolder{Dir: dir, Files: files, Bytes: bytes})
			}
		}
	}
	return waiting, nil
}

func sameFolder(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

// measure counts the files below dir.
func measure(dir string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !IsFile(path, entry.Type()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}

// start plans the move of a folder and carries it out.
func (r *run) start(source string) {
	if sameFolder(filepath.Dir(source), r.root) {
		return
	}
	if inside, err := Contains(source, r.root); err != nil || inside {
		r.res.problem("%s holds the imports folder and was not moved.", source)
		return
	}
	target, err := r.freeName(r.root, filepath.Base(source))
	if err != nil {
		r.res.problem("Cannot move %s: %v", source, err)
		return
	}
	id, err := r.Journal.Plan(source, target)
	if err != nil {
		r.res.problem("Cannot move %s: %v", source, err)
		return
	}
	r.advance(Move{ID: id, SourceDir: source, TargetDir: target, State: StatePlanned})
}

// freeName returns name in dir, numbered if something else has it or if saved
// ratings and the like still name a folder that was there: the photos that move in
// must not get those of others.
func (r *run) freeName(dir, name string) (string, error) {
	for number := 1; number < maxNames; number++ {
		path := filepath.Join(dir, name)
		if number > 1 {
			path += " (" + strconv.Itoa(number) + ")"
		}
		_, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			used, err := r.Journal.Uses(path)
			if err != nil {
				return "", err
			}
			if used {
				logger.Log.Debug("imports: saved data names a folder that is gone", "path", path)
				continue
			}
			return path, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no free name for %q in %s", name, dir)
}

// exists reports whether anything is at path. It fails if that cannot be told.
func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// isFolder reports whether path is a folder, false if nothing is there. A link
// or a file is an error.
func isFolder(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a folder", path)
	}
	return true, nil
}

func hiddenPath(row Move) string {
	return filepath.Join(filepath.Dir(row.TargetDir), HiddenPrefix+strconv.FormatInt(row.ID, 10))
}

// advance continues a move from what is saved and what is on the disk.
func (r *run) advance(row Move) {
	logger.Log.Debug("imports: advancing move", "id", row.ID, "state", row.State, "source", row.SourceDir, "target", row.TargetDir)
	source, err := isFolder(row.SourceDir)
	if err != nil {
		r.res.problem("Cannot move %s: %v", row.SourceDir, err)
		return
	}
	switch row.State {
	case StateRecorded:
		// ClearSources removes the originals. After a rename there are none.
		if !source && r.parentExists(row) {
			r.finish(row)
		}
	case StatePlanned:
		r.advancePlanned(row, source)
	case StateCopied:
		r.advanceCopied(row, source)
	default:
		r.res.problem("Cannot move %s: unknown state %q", row.SourceDir, row.State)
	}
}

// parentExists reports whether the drive and folder of the target are there.
// Without them nothing can be told about a move, so its row has to stay.
func (r *run) parentExists(row Move) bool {
	parent := filepath.Dir(row.TargetDir)
	info, err := os.Stat(parent)
	if err == nil && info.IsDir() {
		return true
	}
	r.res.problem("%s is not available. Connect its drive to finish moving %s.", parent, row.SourceDir)
	return false
}

func (r *run) advancePlanned(row Move, source bool) {
	target, err := exists(row.TargetDir)
	if err != nil {
		r.res.problem("Cannot move %s: %v", row.SourceDir, err)
		return
	}
	if source && !target && filepath.Dir(row.TargetDir) != r.root {
		// The user chose another imports folder since this was planned.
		if !r.discardHidden(&row) {
			return
		}
		next, err := r.freeName(r.root, filepath.Base(row.SourceDir))
		if err != nil || !r.retarget(&row, next) {
			r.res.problem("Cannot move %s to the new imports folder: %v", row.SourceDir, err)
			return
		}
	} else if !source && !r.parentExists(row) {
		return
	}

	switch {
	case !source && !target:
		logger.Log.Warn("imports: folder to move is gone", "source", row.SourceDir, "target", row.TargetDir)
		if found, err := exists(hiddenPath(row)); err == nil && found {
			r.res.problem("%s is gone. An unfinished copy of it is in %s.", row.SourceDir, hiddenPath(row))
		}
		r.finish(row)
	case !source:
		if _, err := isFolder(row.TargetDir); err != nil {
			r.res.problem("Cannot move %s: %v", row.SourceDir, err)
			return
		}
		r.commit(row, false)
	default:
		if !r.discardHidden(&row) {
			return
		}
		if taken, err := exists(row.TargetDir); err != nil || taken {
			next, err := r.freeName(filepath.Dir(row.TargetDir), filepath.Base(row.SourceDir))
			if err != nil || !r.retarget(&row, next) {
				r.res.problem("Cannot move %s: no free name: %v", row.SourceDir, err)
				return
			}
		}
		r.renameOrCopy(row)
	}
}

func (r *run) retarget(row *Move, target string) bool {
	if err := r.Journal.Retarget(row.ID, target); err != nil {
		logger.Log.Error("imports: failed to save new target", "id", row.ID, "target", target, "error", err)
		return false
	}
	row.TargetDir = target
	return true
}

func (r *run) finish(row Move) {
	if err := r.Journal.Finish(row.ID); err != nil {
		r.res.problem("Cannot forget the finished move of %s: %v", row.SourceDir, err)
	}
}

func (r *run) renameOrCopy(row Move) {
	if r.BeforeMove != nil {
		if err := r.BeforeMove(row.SourceDir); err != nil {
			r.res.problem("%s was not moved: %v", row.SourceDir, err)
			r.finish(row)
			return
		}
	}
	renameErr := r.ops.rename(row.SourceDir, row.TargetDir)
	if renameErr == nil {
		r.commit(row, true)
		return
	}
	logger.Log.Debug("imports: rename failed", "source", row.SourceDir, "target", row.TargetDir, "error", renameErr)

	files, bytes, err := measure(row.SourceDir)
	if err != nil {
		r.res.problem("Cannot read %s: %v", row.SourceDir, err)
		r.finish(row)
		return
	}
	if files == 0 {
		// Nothing to copy. What is left there stays.
		r.finish(row)
		return
	}
	if !r.byCopy {
		r.res.NeedCopy = append(r.res.NeedCopy, WaitingFolder{Dir: row.SourceDir, Files: files, Bytes: bytes})
		// The row must not wait for the user. A new import can take the target name
		// meanwhile, and if the system then emptied the cache, the row would look
		// like a finished rename and pull old ratings onto the new photos.
		r.finish(row)
		return
	}
	r.copyFolder(row, bytes)
}

func (r *run) advanceCopied(row Move, source bool) {
	if !r.parentExists(row) {
		return
	}
	hidden := hiddenPath(row)
	copied, err := isFolder(hidden)
	if err != nil {
		r.res.problem("Cannot move %s: %v", row.SourceDir, err)
		return
	}
	target, err := exists(row.TargetDir)
	if err != nil {
		r.res.problem("Cannot move %s: %v", row.SourceDir, err)
		return
	}
	switch {
	case copied:
		r.publish(row)
	case target:
		if _, err := isFolder(row.TargetDir); err != nil {
			r.res.problem("Cannot move %s: %v", row.SourceDir, err)
			return
		}
		r.commit(row, false)
	case source:
		if err := r.Journal.MarkPlanned(row.ID); err != nil {
			r.res.problem("Cannot move %s: %v", row.SourceDir, err)
			return
		}
		row.State = StatePlanned
		r.advancePlanned(row, source)
	default:
		logger.Log.Warn("imports: folder to move and its copy are gone", "source", row.SourceDir, "target", row.TargetDir)
		r.finish(row)
	}
}

// publish gives the verified copy its name and commits the move.
func (r *run) publish(row Move) {
	taken, err := exists(row.TargetDir)
	if err != nil {
		r.res.problem("Cannot move %s: %v", row.SourceDir, err)
		return
	}
	if taken {
		next, err := r.freeName(filepath.Dir(row.TargetDir), filepath.Base(row.SourceDir))
		if err != nil || !r.retarget(&row, next) {
			r.res.problem("Cannot move %s: no free name: %v", row.SourceDir, err)
			return
		}
	}
	if err := r.ops.rename(hiddenPath(row), row.TargetDir); err != nil {
		r.res.problem("Cannot finish the copy of %s: %v", row.SourceDir, err)
		return
	}
	r.commit(row, false)
}

// commit points the stored paths at the target. renamed says that the source was
// renamed just now, so that it can be renamed back if that fails.
func (r *run) commit(row Move, renamed bool) {
	// The new names must be on the disk before the database says so.
	err := r.ops.SyncDir(filepath.Dir(row.TargetDir))
	if err == nil {
		if parent := filepath.Dir(row.SourceDir); parent != filepath.Dir(row.TargetDir) {
			if syncErr := r.ops.SyncDir(parent); syncErr != nil && !errors.Is(syncErr, fs.ErrNotExist) {
				err = syncErr
			}
		}
	}
	if err == nil {
		if err = r.Journal.Commit(row.ID); err != nil && r.stateOf(row.ID) == StateRecorded {
			logger.Log.Warn("imports: commit reported an error but was saved", "id", row.ID, "error", err)
			err = nil
		}
	}
	if err != nil {
		r.res.problem("Cannot save the new place of %s: %v", row.SourceDir, err)
		if renamed {
			if backErr := r.ops.rename(row.TargetDir, row.SourceDir); backErr != nil {
				r.res.problem("The photos of %s are now in %s. CullSnap will finish at the next start: %v", row.SourceDir, row.TargetDir, backErr)
				return
			}
			r.finish(row)
		}
		return
	}
	logger.Log.Info("imports: folder moved", "from", row.SourceDir, "to", row.TargetDir)
	r.res.Moved = append(r.res.Moved, MovedFolder{From: row.SourceDir, To: row.TargetDir})
	if left, err := exists(row.SourceDir); err == nil && !left {
		r.finish(row)
	}
}

func (r *run) stateOf(id int64) State {
	rows, err := r.Journal.Pending()
	if err != nil {
		return ""
	}
	for _, row := range rows {
		if row.ID == id {
			return row.State
		}
	}
	return ""
}

// replaceRoots updates the values that name an old imports folder itself, which
// may have been opened like any folder, once all its device folders are gone.
func (r *run) replaceRoots() {
	for _, old := range r.sourceRoots() {
		folders, err := deviceFolders(old)
		if err != nil || len(folders) > 0 {
			continue
		}
		mentioned, err := r.Journal.Mentions(old)
		if err != nil {
			r.res.problem("Cannot check the saved paths: %v", err)
			continue
		}
		if !mentioned {
			continue
		}
		if err := r.useRoot(); err != nil {
			r.res.problem("%v", err)
			return
		}
		if sameFolder(old, r.root) {
			continue
		}
		if err := r.Journal.ReplaceFolder(old, r.root); err != nil {
			r.res.problem("Cannot update the saved paths: %v", err)
		}
	}
}
