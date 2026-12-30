package vlm

import (
	"archive/tar"
	"compress/gzip"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	llamaServerBinary = "llama-server"

	// llamaExtractPrefix marks unfinished installs, so that ones left by a crash
	// can be recognized and removed.
	llamaExtractPrefix = "llama-extract-"

	// maxLlamaArchiveBytes bounds what one archive may unpack to. The pinned
	// builds need about 50 MB.
	maxLlamaArchiveBytes = 512 * 1024 * 1024
)

// LlamaServerArchivePath returns the staging location for the downloaded
// llama.cpp release. It includes the build, so an interrupted download of an
// older build is never resumed into this one.
func LlamaServerArchivePath(cullsnapDir string) string {
	return LlamaServerDir(cullsnapDir) + ".tar.gz"
}

// LlamaServerRuntimeReady reports whether the pinned llama-server build looks
// installed. Looking for the binary is enough to tell the user that a setup is
// missing. The content of the files is checked each time the engine starts.
func LlamaServerRuntimeReady(cullsnapDir string) bool {
	info, err := os.Lstat(LlamaServerBinaryPath(cullsnapDir))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// ExtractLlamaServer installs a llama.cpp release archive into destDir,
// replacing whatever is there. Files go to a new sibling folder first, which is
// renamed at the end, so destDir is always either absent or complete. Starting
// from an empty folder also means no existing link can redirect a write.
//
// It returns the number of files and links installed.
func ExtractLlamaServer(archivePath, destDir string) (int, error) {
	if logger.Log != nil {
		logger.Log.Debug("vlm: extracting llama-server", "archive", archivePath, "dest", destDir)
	}

	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return 0, fmt.Errorf("vlm: create engine folder: %w", err)
	}
	tmpDir, err := os.MkdirTemp(parent, llamaExtractPrefix)
	if err != nil {
		return 0, fmt.Errorf("vlm: create extract folder: %w", err)
	}
	defer func() {
		// Already renamed away on success, in which case this does nothing.
		if removeErr := os.RemoveAll(tmpDir); removeErr != nil && logger.Log != nil {
			logger.Log.Warn("vlm: could not remove extract folder", "path", tmpDir, "error", removeErr)
		}
	}()

	count, err := extractLlamaArchive(archivePath, tmpDir)
	if err != nil {
		return 0, err
	}
	info, err := os.Lstat(filepath.Join(tmpDir, llamaServerBinary))
	if err != nil {
		return 0, fmt.Errorf("vlm: archive has no usable %s: %w", llamaServerBinary, err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return 0, fmt.Errorf("vlm: archive has no usable %s", llamaServerBinary)
	}

	if err := os.RemoveAll(destDir); err != nil {
		return 0, fmt.Errorf("vlm: remove previous engine: %w", err)
	}
	if err := os.Rename(tmpDir, destDir); err != nil {
		return 0, fmt.Errorf("vlm: install engine: %w", err)
	}
	if logger.Log != nil {
		logger.Log.Debug("vlm: llama-server extracted", "files", count, "dest", destDir)
	}
	return count, nil
}

// extractLlamaArchive writes the needed members of the archive into dir, which
// must be new and empty. Links are created last, so no file is written through one.
func extractLlamaArchive(archivePath, dir string) (int, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return 0, fmt.Errorf("vlm: open engine archive: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only file close

	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("vlm: read engine archive: %w", err)
	}
	defer gz.Close() //nolint:errcheck // read-only close

	links := make(map[string]string)
	remaining := int64(maxLlamaArchiveBytes)
	count := 0
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("vlm: read engine archive: %w", err)
		}
		name, ok := llamaMemberName(header.Name)
		if !ok || !llamaMemberKept(name) {
			continue
		}

		switch header.Typeflag {
		case tar.TypeReg:
			if header.Size > remaining {
				return 0, fmt.Errorf("vlm: engine archive unpacks to more than %d bytes", int64(maxLlamaArchiveBytes))
			}
			remaining -= header.Size
			if err := writeNewFile(filepath.Join(dir, name), llamaMemberMode(name), reader); err != nil {
				return 0, err
			}
			count++
		case tar.TypeSymlink:
			links[name] = header.Linkname
		default:
			return 0, fmt.Errorf("vlm: engine archive member %q has unexpected type %q", name, header.Typeflag)
		}
	}

	for name, target := range links {
		// Library version links point at a sibling. Anything else could make the
		// engine load code from outside its own folder.
		if !isPlainName(target) || !llamaMemberKept(target) {
			return 0, fmt.Errorf("vlm: engine archive link %q has unsafe target %q", name, target)
		}
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			return 0, fmt.Errorf("vlm: create engine link %q: %w", name, err)
		}
		count++
	}
	for name := range links {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return 0, fmt.Errorf("vlm: engine archive link %q is broken: %w", name, err)
		}
	}
	return count, nil
}

// llamaMemberName returns the file name of a member that sits directly in the
// release folder. The release is flat, so nested, absolute and ".." paths are
// all rejected by the same rule.
func llamaMemberName(member string) (string, bool) {
	name, ok := strings.CutPrefix(member, llamaServerRelease+"/")
	return name, ok && isPlainName(name)
}

// isPlainName reports whether name is a file name without any path to it, on
// every platform.
func isPlainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:\x00")
}

// llamaMemberKept reports whether an archive member is needed at runtime. The
// release bundles over a dozen other programs, which have no reason to be on the
// user's disk.
func llamaMemberKept(name string) bool {
	return name == llamaServerBinary || isSharedLibrary(name) ||
		strings.HasPrefix(name, "LICENSE") || strings.HasPrefix(name, "NOTICE")
}

// isSharedLibrary matches macOS and Linux libraries, including versioned names
// such as "libllama.so.1.1.1".
func isSharedLibrary(name string) bool {
	return strings.HasPrefix(name, "lib") &&
		(strings.HasSuffix(name, ".dylib") || strings.HasSuffix(name, ".so") || strings.Contains(name, ".so."))
}

// llamaMemberMode ignores the mode in the archive: only the program needs to be
// executable, and nothing should be writable by others.
func llamaMemberMode(name string) os.FileMode {
	if name == llamaServerBinary {
		return 0o755
	}
	return 0o644
}

// writeNewFile copies src into a file that must not exist yet, so a duplicate
// archive member is an error instead of a silent overwrite.
func writeNewFile(path string, mode os.FileMode, src io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return fmt.Errorf("vlm: create engine file: %w", err)
	}
	if _, err := io.Copy(f, src); err != nil {
		_ = f.Close()
		return fmt.Errorf("vlm: write engine file %q: %w", filepath.Base(path), err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("vlm: close engine file %q: %w", filepath.Base(path), err)
	}
	return nil
}

// RemoveOldLlamaServers deletes engine files that the pinned build does not use:
// other builds, unfinished installs, and the loose files that earlier versions
// put straight into bin/. That folder also holds ffmpeg and dcraw, so only names
// that belong to llama.cpp are touched.
func RemoveOldLlamaServers(cullsnapDir string) error {
	return removeLlamaServers(cullsnapDir, llamaServerRelease)
}

// RemoveLlamaServer deletes every llama.cpp build, including the pinned one.
func RemoveLlamaServer(cullsnapDir string) error {
	return removeLlamaServers(cullsnapDir, "")
}

func removeLlamaServers(cullsnapDir, keep string) error {
	binDir := filepath.Join(cullsnapDir, binSubdir)
	entries, err := os.ReadDir(binDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("vlm: list engine folder: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if name == keep || !isLlamaServerFile(name, entry.IsDir()) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(binDir, name)); err != nil {
			errs = append(errs, fmt.Errorf("vlm: remove %q: %w", name, err))
			continue
		}
		if logger.Log != nil {
			logger.Log.Debug("vlm: removed engine file", "name", name)
		}
	}
	return errors.Join(errs...)
}

// isLlamaServerFile reports whether an entry of bin/ was put there by this package.
func isLlamaServerFile(name string, isDir bool) bool {
	if isDir {
		return strings.HasPrefix(name, "llama-b") || strings.HasPrefix(name, llamaExtractPrefix)
	}
	if name == llamaServerBinary || strings.HasPrefix(name, llamaServerBinary+".") ||
		strings.HasPrefix(name, "llama-b") {
		return true
	}
	if strings.HasPrefix(name, "ggml-") {
		return strings.HasSuffix(name, ".metal") || strings.HasSuffix(name, ".h")
	}
	for _, prefix := range []string{"libllama", "libggml", "libmtmd", "libllava"} {
		if strings.HasPrefix(name, prefix) {
			return isSharedLibrary(name)
		}
	}
	return false
}
