// Package provision installs the third-party binaries CullSnap downloads at
// runtime (FFmpeg, ONNX Runtime) and guarantees that only known files are used.
//
// Every binary is pinned to the SHA-256 of the installed file itself, not of the
// archive it came in. That one hash covers both a fresh download and a file that
// is already on disk, so copies left by versions that did not verify anything,
// or cut short by a crash, are caught as well.
package provision

import (
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"cullsnap/internal/netguard"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// downloadTimeout bounds a download that is too slow to be of use.
	downloadTimeout = 10 * time.Minute

	// maxBytes bounds both the download and the unpacked file, so that a hostile
	// archive cannot fill the disk before its hash is known. A file cut off here
	// fails verification.
	maxBytes = 512 * 1024 * 1024

	partialSuffix = ".partial"

	// installedPerm is only applied after verification.
	installedPerm = 0o755
)

// ErrChecksumMismatch reports a file whose content is not the pinned one.
var ErrChecksumMismatch = errors.New("checksum mismatch")

// stallTimeout is how long a download may go without receiving anything.
var stallTimeout = time.Minute

// Binary describes a file to install from a release archive.
type Binary struct {
	// URL is the archive to download.
	URL string
	// SHA256 is the lowercase hex digest of the unpacked file.
	SHA256 string
	// Unpack returns the content of the file inside the archive.
	Unpack func(archive io.Reader) (io.Reader, error)
}

// Verify returns nil only if the file at path has the given SHA-256 digest.
// Content that differs is reported as ErrChecksumMismatch.
func Verify(path, wantSHA256 string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open file to verify: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only file

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("failed to read %s to verify it: %w", path, err)
	}
	return compare(path, hex.EncodeToString(h.Sum(nil)), wantSHA256)
}

// Ensure makes sure the pinned file is at path, downloading it if it is missing
// or its content differs. The file may only be used if Ensure returns nil.
//
// On failure an existing file is left as it was, because it may be the user's own.
func Ensure(ctx context.Context, path string, b Binary) error {
	// A missing pin is a mistake in the code and must not turn verification off.
	if len(b.SHA256) != hex.EncodedLen(sha256.Size) {
		return fmt.Errorf("no valid SHA-256 pinned for %s", b.URL)
	}

	err := Verify(path, b.SHA256)
	if err == nil {
		logger.Log.Debug("provision: existing file verified", "path", path)
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		logger.Log.Warn("provision: existing file rejected, downloading it again", "path", path, "error", err)
	}

	if err := download(ctx, path, b); err != nil {
		return fmt.Errorf("failed to install %s: %w", filepath.Base(path), err)
	}
	return nil
}

// download fetches the binary into a temporary file and moves it to path once
// verified, so path never holds partial or unverified content.
func download(ctx context.Context, path string, b Binary) error {
	logger.Log.Info("provision: downloading", "url", b.URL, "path", path)

	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := netguard.Do(http.DefaultClient, req, stallTimeout)
	if err != nil {
		return fmt.Errorf("failed to download: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download %s: %s", b.URL, resp.Status)
	}

	content, err := b.Unpack(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return fmt.Errorf("failed to unpack %s: %w", b.URL, err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create %s: %w", dir, err)
	}
	removeStalePartials(dir)
	// Same directory as path, so that the final rename is atomic.
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*"+partialSuffix)
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	defer func() {
		_ = tmp.Close() // already closed on success
		if err := os.Remove(tmp.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logger.Log.Warn("provision: failed to remove temporary file", "path", tmp.Name(), "error", err)
		}
	}()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(content, maxBytes)); err != nil {
		return fmt.Errorf("failed to download and unpack %s: %w", b.URL, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to finish writing %s: %w", tmp.Name(), err)
	}
	if err := compare(b.URL, hex.EncodeToString(h.Sum(nil)), b.SHA256); err != nil {
		return err
	}

	if err := os.Chmod(tmp.Name(), installedPerm); err != nil {
		return fmt.Errorf("failed to make file executable: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("failed to move verified file into place: %w", err)
	}
	logger.Log.Info("provision: installed and verified", "path", path)
	return nil
}

// removeStalePartials deletes temporary files left by a CullSnap that was killed
// while downloading. Newer ones are kept: another instance may be writing them.
func removeStalePartials(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		logger.Log.Warn("provision: failed to look for old temporary files", "dir", dir, "error", err)
		return
	}
	for _, entry := range entries {
		// The leading dot separates these from the resumable downloads of internal/vlm.
		if !strings.HasPrefix(entry.Name(), ".") || !strings.HasSuffix(entry.Name(), partialSuffix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) <= downloadTimeout {
			continue
		}
		stale := filepath.Join(dir, entry.Name())
		if err := os.Remove(stale); err != nil {
			logger.Log.Warn("provision: failed to remove old temporary file", "path", stale, "error", err)
			continue
		}
		logger.Log.Debug("provision: removed old temporary file", "path", stale)
	}
}

func compare(source, got, want string) error {
	if got != want {
		return fmt.Errorf("%w: %s has SHA-256 %s, want %s", ErrChecksumMismatch, source, got, want)
	}
	return nil
}
