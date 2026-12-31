// Package imports holds the rules for the folder that imported photos go to.
//
// The photos in it are the user's originals, possibly the only copies, so
// nothing may delete or replace a file there.
package imports

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// CheckFolder reports why dir, a folder the user chose, cannot be the imports
// folder. forbidden holds CullSnap's own and temporary folders, which get
// emptied: dir may neither be in one nor hold one. The user's home folder is
// allowed although it holds some of them.
func CheckFolder(dir string, forbidden []string) error {
	logger.Log.Debug("imports: checking folder", "dir", dir, "forbidden", forbidden)
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("choose a folder by its full path, not %q", dir)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the folder %q does not exist", dir)
	}
	if err != nil {
		return fmt.Errorf("cannot open the folder %q: %w", dir, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("cannot open the folder %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a folder", dir)
	}
	if filepath.Dir(resolved) == resolved {
		return fmt.Errorf("%q is a whole drive — choose a folder on it", dir)
	}

	isHome := false
	if home, err := paths.Home(); err == nil && filepath.IsAbs(home) {
		home = resolveExisting(home)
		isHome = within(home, resolved) && within(resolved, home)
	}
	for _, other := range forbidden {
		if other == "" {
			continue
		}
		if !filepath.IsAbs(other) {
			return fmt.Errorf("cannot check the folder %q against %q", dir, other)
		}
		resolvedOther := resolveExisting(other)
		if within(resolvedOther, resolved) {
			return fmt.Errorf("%q cannot be used, because files in %q can be deleted — choose another folder", dir, other)
		}
		if !isHome && within(resolved, resolvedOther) {
			return fmt.Errorf("%q cannot be used, because it contains %q, where files can be deleted — choose another folder", dir, other)
		}
	}
	return CheckWritable(dir)
}

// CheckWritable reports whether a file can be created in dir.
func CheckWritable(dir string) error {
	probe, err := os.CreateTemp(dir, ".cullsnap-write-test-*")
	if err != nil {
		logger.Log.Debug("imports: folder is not writable", "dir", dir, "error", err)
		return WriteError(dir, err)
	}
	if err := probe.Close(); err != nil {
		logger.Log.Debug("imports: failed to close the test file", "path", probe.Name(), "error", err)
	}
	if err := os.Remove(probe.Name()); err != nil {
		logger.Log.Warn("imports: failed to remove the test file", "path", probe.Name(), "error", err)
	}
	return nil
}

// WriteError explains why nothing can be saved in dir, or dir cannot be created.
func WriteError(dir string, err error) error { return writeError(dir, runtime.GOOS, err) }

func writeError(dir, goos string, err error) error {
	// The cause without the name of the file that was tried, which is often the
	// test file of CheckWritable and means nothing to the person who reads it.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	if goos == "windows" && errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("cannot save files in %q. \"Controlled folder access\" in Windows Security may be blocking CullSnap: %w", dir, err)
	}
	return fmt.Errorf("cannot save files in %q: %w", dir, err)
}

// Contains reports whether child is parent or lies inside it, following links.
// Neither has to exist. Case is ignored on macOS and Windows.
func Contains(parent, child string) (bool, error) {
	if !filepath.IsAbs(parent) || !filepath.IsAbs(child) {
		return false, fmt.Errorf("cannot compare the folders %q and %q: both need a full path", parent, child)
	}
	return within(resolveExisting(parent), resolveExisting(child)), nil
}

// IsFile reports whether path, which has the given mode, is a file with content of
// its own and not a link or a special file. Go calls the files that OneDrive keeps
// online irregular, but the photos in them are as real as any other, and one of
// them can be the only copy.
func IsFile(path string, mode fs.FileMode) bool {
	if mode.IsRegular() {
		return true
	}
	if mode.Type() != fs.ModeIrregular {
		return false
	}
	_, err := os.Readlink(path) // a Windows junction is irregular too
	return err != nil
}

// earlierStaging is where earlier versions kept unfinished gphoto2 downloads,
// beside the imported photos.
const earlierStaging = "gphoto2 staging"

// HoldsImports reports whether dir, a folder that earlier versions imported to,
// still holds any file. What cannot be read counts, because it may be a photo.
func HoldsImports(dir string) bool {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved // WalkDir does not follow a link, not even the first one
	}
	// EvalSymlinks does not follow a Windows junction.
	if target, err := os.Readlink(dir); err == nil && filepath.IsAbs(target) {
		dir = target
	}
	found := false
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			logger.Log.Warn("imports: cannot read earlier imports", "path", path, "error", err)
			found = true
		case entry.IsDir() && path == filepath.Join(dir, earlierStaging):
			return filepath.SkipDir
		case IsFile(path, entry.Type()) && entry.Name() != ".DS_Store":
			found = true
		}
		if found {
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// SyncProvider returns the name of the service that uploads the files in dir, or
// "" if none is known to.
func SyncProvider(dir string) string {
	for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		root := os.Getenv(name)
		if root == "" {
			continue
		}
		if inside, err := Contains(root, dir); err == nil && inside {
			return "OneDrive"
		}
	}
	return ""
}

// resolveExisting follows the links in the longest part of path that exists.
func resolveExisting(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for current := path; ; {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}

// within compares two clean absolute paths component by component, so that
// /a/bc is not inside /a/b.
func within(parent, child string) bool {
	parts := func(path string) []string {
		return slices.DeleteFunc(strings.Split(path, string(filepath.Separator)), func(part string) bool { return part == "" })
	}
	p, c := parts(parent), parts(child)
	if len(p) > len(c) {
		return false
	}
	same := func(a, b string) bool { return a == b }
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		same = strings.EqualFold
	}
	return slices.EqualFunc(p, c[:len(p)], same)
}
