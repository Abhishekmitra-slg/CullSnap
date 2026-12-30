package device

import (
	"context"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/scanner"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// maxFileCount is a safety limit to prevent runaway imports from consuming
// excessive disk space or time.
const maxFileCount = 50000

var allowedBinDirs = []string{
	"/usr/bin/",
	"/usr/local/bin/",
	"/usr/sbin/",
	"/bin/",
	"/sbin/",
	"/opt/homebrew/bin/",
	// Homebrew's bin folders only hold links to these.
	"/usr/local/Cellar/",
	"/opt/homebrew/Cellar/",
}

// homebrewBinDirs are missing from the PATH of an app started from the Finder.
var homebrewBinDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func resolveSecureBinary(name string) (string, error) {
	path, err := exec.LookPath(name)
	for _, dir := range homebrewBinDirs {
		if err == nil {
			break
		}
		path, err = exec.LookPath(filepath.Join(dir, name))
	}
	if err != nil {
		return "", fmt.Errorf("%s not found: %w", name, err)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("cannot resolve absolute path for %s: %w", name, err)
	}

	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", fmt.Errorf("cannot resolve symlinks for %s: %w", name, err)
	}

	for _, prefix := range allowedBinDirs {
		if strings.HasPrefix(realPath, prefix) {
			return realPath, nil
		}
	}

	return "", fmt.Errorf("%s found at %s which is not in a trusted directory", name, realPath)
}

var sanitizeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// SanitizeSerial strips unsafe characters from a device serial number,
// returning a safe directory name component. Path traversal sequences
// like "../" are neutralized by replacing special chars and calling
// filepath.Base. "." and ".." contain no special chars, so they are rejected
// separately: a device chooses its own serial and callers join it to a path.
func SanitizeSerial(serial string) string {
	if serial == "" {
		return "_"
	}
	cleaned := sanitizeRe.ReplaceAllString(serial, "_")
	if cleaned == "." || cleaned == ".." {
		return "_"
	}
	return filepath.Base(cleaned)
}

// checkNotOnDevice refuses an imports folder on the device that is being
// imported from: the photos would be gone once the device is cleared.
func checkNotOnDevice(dev Device, baseDir string) error {
	mount := dev.MountPath
	if mount == "" {
		return nil
	}
	if mount == filepath.VolumeName(mount) {
		mount += string(filepath.Separator) // "E:" alone is a relative path
	}
	inside, err := imports.Contains(mount, baseDir)
	if err != nil {
		return fmt.Errorf("device: cannot check the imports folder: %w", err)
	}
	if inside {
		return fmt.Errorf("device: the imports folder %s is on the device you are importing from — choose another one in Settings", baseDir)
	}
	return nil
}

// validateDestDir ensures the destination directory is under the imports folder.
// Prevents path traversal attacks from malicious serial numbers or crafted paths.
func validateDestDir(destDir, baseDir string) error {
	absDir, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("invalid destination path: %w", err)
	}
	absBaseDir, err := filepath.Abs(baseDir)
	if err != nil {
		return fmt.Errorf("invalid imports folder path: %w", err)
	}
	// Must be strictly under baseDir (not equal to it).
	if !strings.HasPrefix(absDir, absBaseDir+string(filepath.Separator)) {
		return fmt.Errorf("destination must be inside the imports folder")
	}
	return nil
}

// reportLinksLeavingFolder counts and logs the entries below rootDir that cannot
// be resolved or that lead out of it. It deletes nothing: the folder belongs to
// the user, who may keep links of their own in it. The importers do not create
// any, and check every name that a device supplies.
func reportLinksLeavingFolder(rootDir string) int {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return 0
	}
	// Resolve symlinks in the root itself so comparisons work on systems
	// where temp dirs are symlinked (e.g., macOS /var -> /private/var).
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return 0
	}
	found := 0
	_ = filepath.Walk(absRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || path == absRoot {
			return nil
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			resolved, err = filepath.Abs(resolved)
		}
		if err == nil && (resolved == resolvedRoot || strings.HasPrefix(resolved, resolvedRoot+string(filepath.Separator))) {
			return nil
		}
		logger.Log.Warn("device: entry leads out of the import folder or cannot be resolved", "path", path, "error", err)
		found++
		return nil
	})
	return found
}

// countFilesRecursive counts all non-directory entries under dir, recursively,
// leaving out the hidden ones so that the count matches what the app shows.
// Returns 0 if the directory does not exist or cannot be read.
func countFilesRecursive(dir string) int {
	count := 0
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if scanner.IsHidden(dir, path) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.IsDir() {
			count++
		}
		return nil
	})
	return count
}

// copyChunk is how much copyFile copies before it looks for a cancel again.
const copyChunk = 1 << 20

// copyFile copies a single file from src to dst. After an error, also when ctx is
// cancelled, dst may be left incomplete.
func copyFile(ctx context.Context, src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // G304: src from DCIM walk
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	// dst must be new: a file in the imports folder is never replaced.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666) //nolint:gosec // G304: dst validated by validateDestDir
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Unlike a reader of our own, CopyN lets the system copy the data itself.
		if _, err := io.CopyN(out, in, copyChunk); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
	}
	// The original may be deleted soon after, so do not leave the copy in memory.
	if err := out.Sync(); err != nil {
		return err
	}

	return out.Close()
}

// countFiles returns the number of non-directory entries in dir.
// Returns 0 if the directory does not exist or cannot be read.
func countFiles(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() {
			count++
		}
	}
	return count
}

// removePartFiles removes the files called name below dir. The Windows import
// uses a name of its own for each run, for the photo that is on its way into the
// folder, so this never touches a file that anything else made.
func removePartFiles(dir, name string) {
	// A root keeps a link in the folder from leading a removal out of it.
	root, err := os.OpenRoot(dir)
	if err != nil {
		logger.Log.Warn("device: cannot look for an unfinished copy", "dir", dir, "error", err)
		return
	}
	defer func() { _ = root.Close() }()
	_ = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() || entry.Name() != name {
			return nil
		}
		if err := root.Remove(path); err != nil {
			logger.Log.Warn("device: failed to remove an unfinished copy", "dir", dir, "path", path, "error", err)
		} else {
			logger.Log.Debug("device: removed an unfinished copy", "dir", dir, "path", path)
		}
		return nil
	})
}
