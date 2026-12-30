package device

import (
	"bytes"
	"context"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/scanner"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// importTimeTolerance covers FAT, which most memory cards use and which
	// stores modification times in steps of two seconds.
	importTimeTolerance = 2 * time.Second

	// maxFailuresInARow ends an import whose card or phone has gone away.
	maxFailuresInARow = 5
)

var errNoDCIM = errors.New("device: no DCIM folder found — if it is a phone, unlock it, allow file access and try again")

// importMu serializes imports: savePhoto checks that a name is free and then
// uses it, which is only safe if nothing else imports at the same time.
var importMu sync.Mutex

// importDCIM copies everything that is not hidden below the DCIM folders of a
// mounted card or phone into destDir and returns how many files are now imported, including those from
// earlier imports.
//
// Photos are irreplaceable and may be deleted from the card afterwards, so it
// never overwrites a file and returns an error if any file could not be copied.
func importDCIM(ctx context.Context, root, destDir string) (int, error) {
	importMu.Lock()
	defer importMu.Unlock()

	dcimPaths, err := findDCIM(root)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, dcimPath := range dcimPaths {
		total += countFilesRecursive(dcimPath)
	}
	logger.Log.Info("device: DCIM enumeration complete", "folders", len(dcimPaths), "total", total)
	if total > maxFileCount {
		return 0, fmt.Errorf("device: too many files (%d, limit is %d)", total, maxFileCount)
	}

	imported, failed, failuresInARow := 0, 0, 0
	taken := map[string]bool{}
	importEntry := func(dcimPath, path string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Such as the "._IMG_1.jpg" files macOS adds to a card, or a phone's trash.
		// The app does not show them, so it does not import them.
		if scanner.IsHidden(dcimPath, path) {
			logger.Log.Debug("device: skipping hidden entry", "path", path)
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if walkErr == nil {
			// A link on the card could point at any file on this computer.
			if !entry.IsDir() && !entry.Type().IsRegular() {
				logger.Log.Warn("device: skipping link or special file", "path", path)
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			walkErr = importFile(ctx, dcimPath, path, destDir, taken)
		}
		if walkErr != nil {
			logger.Log.Warn("device: failed to import", "path", path, "error", walkErr)
			failed++
			failuresInARow++
			if failuresInARow >= maxFailuresInARow {
				return fmt.Errorf("device: stopped after %d failures in a row: %w", failuresInARow, walkErr)
			}
			return nil
		}
		failuresInARow = 0
		imported++
		if imported%100 == 0 {
			logger.Log.Debug("device: import progress", "imported", imported, "total", total)
		}
		return nil
	}
	for _, dcimPath := range dcimPaths {
		err := filepath.WalkDir(dcimPath, func(path string, entry fs.DirEntry, walkErr error) error {
			return importEntry(dcimPath, path, entry, walkErr)
		})
		if err != nil {
			return imported, err
		}
	}
	if failed > 0 {
		// A cancel during the last file ends the walk without an error of its own.
		return imported, errors.Join(notImportedError(failed), ctx.Err())
	}
	return imported, nil
}

// findDCIM returns root/DCIM or, for phones on Linux whose mount holds one folder
// per storage, the DCIM folder of each storage. Finding none is an error: the card
// was removed or the phone is locked, and reporting "0 files imported" as a
// success could pass for an empty device. A link does not count as a DCIM folder.
func findDCIM(root string) ([]string, error) {
	// An unreadable folder is kept: walking it fails, which is then reported.
	isDCIM := func(path string) bool {
		info, err := os.Lstat(path)
		if err != nil {
			return !errors.Is(err, fs.ErrNotExist)
		}
		return info.IsDir()
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("device: cannot read the device — it may have been removed: %w", err)
	}
	if dcimPath := filepath.Join(root, "DCIM"); isDCIM(dcimPath) {
		return []string{dcimPath}, nil
	}
	var found []string
	for _, entry := range entries {
		if dcimPath := filepath.Join(root, entry.Name(), "DCIM"); entry.IsDir() && isDCIM(dcimPath) {
			found = append(found, dcimPath)
		}
	}
	if len(found) == 0 {
		return nil, errNoDCIM
	}
	return found, nil
}

// notImportedError tells the user that an import is incomplete.
func notImportedError(count int) error {
	return fmt.Errorf("device: %d files or folders on the device could not be imported — do not delete photos from it, and try again", count)
}

func importFile(ctx context.Context, dcimPath, path, destDir string, taken map[string]bool) error {
	rel, err := filepath.Rel(dcimPath, path)
	if err != nil {
		return fmt.Errorf("failed to get relative path: %w", err)
	}
	target := filepath.Join(destDir, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("failed to create import folder: %w", err)
	}
	return savePhoto(ctx, path, target, taken, true)
}

// savePhoto copies src to target. Cameras reuse names such as IMG_0001, so if
// target is a different photo, src is saved as "IMG_0001 (2).JPG" instead. If
// src was imported before, nothing is copied.
//
// taken holds the files that already belong to another photo of this import. A
// phone's two storages can hold photos alike in name, size and time, so for those
// files only the content can tell whether src was imported. Without trustTime, that
// goes for all files.
func savePhoto(ctx context.Context, src, target string, taken map[string]bool, trustTime bool) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("failed to read photo: %w", err)
	}

	ext := filepath.Ext(target)
	base := strings.TrimSuffix(target, ext)
	for number := 1; ; number++ {
		if number > 1 {
			target = fmt.Sprintf("%s (%d)%s", base, number, ext)
		}
		existing, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to check for an earlier import: %w", err)
		}
		if !imports.IsFile(target, existing.Mode()) || existing.Size() != srcInfo.Size() {
			continue
		}
		if trustTime && !taken[takenKey(target)] && timeKnown(srcInfo.ModTime()) && existing.ModTime().Sub(srcInfo.ModTime()).Abs() <= importTimeTolerance {
			taken[takenKey(target)] = true
			return nil // same name, size and time: imported before
		}
		same, err := sameContent(ctx, src, target)
		if err != nil {
			return fmt.Errorf("failed to compare with an earlier import: %w", err)
		}
		if same {
			taken[takenKey(target)] = true
			keepTime(target, srcInfo.ModTime())
			return nil
		}
	}

	// Copy under a temporary name, so an interrupted import cannot leave a
	// half-written photo that looks complete.
	// The name is new, so that no file of the user's is written over or removed.
	tmp := fmt.Sprintf("%s.%08x.part", target, rand.Uint32()) //nolint:gosec // G404: only has to be unused
	if err := copyFile(ctx, src, tmp); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			_ = os.Remove(tmp)
		}
		return fmt.Errorf("failed to copy photo: %w", err)
	}
	if info, err := os.Stat(tmp); err != nil || info.Size() != srcInfo.Size() {
		_ = os.Remove(tmp)
		return fmt.Errorf("copy is incomplete, want %d bytes", srcInfo.Size())
	}
	// Renaming replaces a file, and one may have appeared during a long copy.
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(tmp)
		return fmt.Errorf("a file named %q appeared during the import", filepath.Base(target))
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to finish copy: %w", err)
	}
	taken[takenKey(target)] = true
	keepTime(target, srcInfo.ModTime())
	return nil
}

// takenKey ignores case because macOS and Windows treat 1.jpg and 1.JPG as one
// file. Where they are two files, this only causes an extra comparison.
func takenKey(path string) string {
	return strings.ToLower(path)
}

// timeKnown reports whether a modification time is real. Phones that do not
// report one show up with the Unix epoch, which would make all photos look alike.
func timeKnown(modified time.Time) bool {
	return modified.Year() >= 1980
}

// keepTime gives an imported photo the time of its original, so the next import
// can skip it without reading it. A failure only makes that import slower.
func keepTime(path string, modified time.Time) {
	if !timeKnown(modified) {
		return
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		logger.Log.Debug("device: failed to set photo time", "path", path, "error", err)
	}
}

// sameContent reports whether two files of the same size are identical.
func sameContent(ctx context.Context, pathA, pathB string) (bool, error) {
	a, err := os.Open(pathA)
	if err != nil {
		return false, err
	}
	defer func() { _ = a.Close() }()
	b, err := os.Open(pathB)
	if err != nil {
		return false, err
	}
	defer func() { _ = b.Close() }()

	bufA, bufB := make([]byte, 64*1024), make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		nA, errA := io.ReadFull(a, bufA)
		nB, errB := io.ReadFull(b, bufB)
		if !bytes.Equal(bufA[:nA], bufB[:nB]) {
			return false, nil
		}
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		switch {
		case errA != nil && !endA:
			return false, errA
		case errB != nil && !endB:
			return false, errB
		case endA || endB:
			return endA == endB, nil
		}
	}
}
