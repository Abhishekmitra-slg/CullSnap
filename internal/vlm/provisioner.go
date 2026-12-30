package vlm

import (
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v3/disk"
)

const (
	modelSubdir    = "models"
	binSubdir      = "bin"
	mlxVenvSubdir  = "mlx-venv"
	mlxModelSubdir = "mlx-models"

	// bufferBytes is added to required disk space as a safety margin (500 MB).
	bufferBytes = 500 * 1024 * 1024

	downloadChunkSize = 256 * 1024 // 256 KB
)

// ModelDownloadPath returns the full path for a model file inside cullsnapDir.
func ModelDownloadPath(cullsnapDir, filename string) string {
	return filepath.Join(cullsnapDir, modelSubdir, filename)
}

// LlamaServerDir returns the folder of the pinned llama.cpp build. The build is
// part of the name, so an install from an older CullSnap is never mistaken for
// the current one.
func LlamaServerDir(cullsnapDir string) string {
	return filepath.Join(cullsnapDir, binSubdir, llamaServerRelease)
}

// LlamaServerBinaryPath returns the full path to the llama-server binary inside cullsnapDir.
func LlamaServerBinaryPath(cullsnapDir string) string {
	return filepath.Join(LlamaServerDir(cullsnapDir), llamaServerBinary)
}

// MLXVenvPath returns the full path to the MLX virtual-environment directory.
func MLXVenvPath(cullsnapDir string) string {
	return filepath.Join(cullsnapDir, mlxVenvSubdir)
}

// MLXModelPath returns the full path to a named MLX model directory.
func MLXModelPath(cullsnapDir, modelName string) string {
	return filepath.Join(cullsnapDir, mlxModelSubdir, modelName)
}

// CheckDiskSpace returns an error if path has fewer than requiredBytes + bufferBytes of free space.
func CheckDiskSpace(path string, requiredBytes int64) error {
	usage, err := disk.Usage(path)
	if err != nil {
		if logger.Log != nil {
			logger.Log.Warn("vlm: provisioner: disk usage query failed", "path", path, "err", err)
		}
		return fmt.Errorf("vlm: disk usage query failed for %q: %w", path, err)
	}

	needed := requiredBytes + bufferBytes
	if int64(usage.Free) < needed {
		if logger.Log != nil {
			logger.Log.Warn("vlm: provisioner: insufficient disk space",
				"path", path,
				"free_bytes", usage.Free,
				"needed_bytes", needed,
			)
		}
		return fmt.Errorf(
			"vlm: insufficient disk space at %q: need %d bytes (%d + %d buffer), have %d bytes free",
			path, needed, requiredBytes, int64(bufferBytes), int64(usage.Free),
		)
	}

	if logger.Log != nil {
		logger.Log.Debug("vlm: provisioner: disk space ok",
			"path", path,
			"free_bytes", usage.Free,
			"required_bytes", requiredBytes,
		)
	}
	return nil
}

// DownloadResult holds metadata about a completed download.
type DownloadResult struct {
	Path      string
	SizeBytes int64
	Duration  time.Duration
}

// shouldSkipHashVerification reports whether the given expectedSHA256 value is
// a documented stub that callers have explicitly opted out of verifying.
// Empty strings are treated as stubs for callers that pre-date the Available
// flag; new callers must supply a real hash or fail loud. Sentinel values
// ("PLACEHOLDER_*", "UNRELEASED_*") mark entries whose download pipeline is
// not yet wired up and should never be reached in practice.
func shouldSkipHashVerification(expectedSHA256 string) bool {
	if expectedSHA256 == "" {
		return true
	}
	if strings.HasPrefix(expectedSHA256, "PLACEHOLDER_") {
		return true
	}
	if strings.HasPrefix(expectedSHA256, "UNRELEASED_") {
		return true
	}
	return false
}

// DownloadFileResumable downloads url to destPath, resuming from a .partial file if present.
//
// SHA256 verification behavior:
//   - Real hex digest: downloaded bytes and any already-present destPath are verified;
//     mismatches trigger a re-download (existing file) or hard error (fresh download).
//   - Empty / "PLACEHOLDER_*" / "UNRELEASED_*": verification is skipped. These are
//     documented stubs — production callers must pass a real hash.
//
// A .partial that cannot be completed, because it belongs to another version of
// the file, is discarded and the download restarts once from the beginning.
//
// progressFn is called with (downloaded, total) after each chunk; total may be -1 if unknown.
func DownloadFileResumable(
	ctx context.Context,
	url, destPath, expectedSHA256 string,
	progressFn func(downloaded, total int64),
) (*DownloadResult, error) {
	result, err := downloadFile(ctx, url, destPath, expectedSHA256, progressFn)
	if !errors.Is(err, errStalePartial) {
		return result, err
	}
	if logger.Log != nil {
		logger.Log.Warn("vlm: provisioner: partial download unusable, restarting", "dest", destPath, "error", err)
	}
	if removeErr := os.Remove(destPath + ".partial"); removeErr != nil && !os.IsNotExist(removeErr) {
		return nil, fmt.Errorf("vlm: remove unusable partial: %w", removeErr)
	}
	return downloadFile(ctx, url, destPath, expectedSHA256, progressFn)
}

// errStalePartial marks a failure caused by the bytes we resumed from, so a
// clean download may still succeed.
var errStalePartial = errors.New("vlm: partial file does not match the download")

// downloadStallTimeout is how long a download may go without receiving anything.
// There is no limit on the total time, since a model can take hours on a slow line.
var downloadStallTimeout = time.Minute

// errDownloadStalled ends a download whose connection went quiet, which would
// otherwise block forever. The partial file stays, so trying again resumes it.
var errDownloadStalled = errors.New("the download stopped receiving data. Check your connection and try again to continue where it left off")

// downloadFile makes a single attempt; see DownloadFileResumable.
func downloadFile(
	ctx context.Context,
	url, destPath, expectedSHA256 string,
	progressFn func(downloaded, total int64),
) (*DownloadResult, error) {
	if logger.Log != nil {
		logger.Log.Debug("vlm: provisioner: download requested", "url", url, "dest", destPath)
	}

	// Ensure destination directory exists.
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return nil, fmt.Errorf("vlm: mkdir for download dest: %w", err)
	}

	skipVerify := shouldSkipHashVerification(expectedSHA256)

	// If the final file already exists, verify its SHA256 before trusting it.
	// A cached file with a hash mismatch (post-upgrade hash change, on-disk
	// corruption, supply-chain tampering) must be re-downloaded, not reused.
	if info, err := os.Stat(destPath); err == nil {
		if skipVerify {
			if logger.Log != nil {
				logger.Log.Debug("vlm: provisioner: file already exists, no hash configured — skipping re-verify",
					"path", destPath, "size", info.Size())
			}
			return &DownloadResult{Path: destPath, SizeBytes: info.Size()}, nil
		}
		got, hashErr := fileSHA256(destPath)
		if hashErr != nil {
			return nil, fmt.Errorf("vlm: re-verify sha256 on cached file: %w", hashErr)
		}
		if strings.EqualFold(got, expectedSHA256) {
			if logger.Log != nil {
				logger.Log.Debug("vlm: provisioner: cached file SHA256 verified",
					"path", destPath, "size", info.Size())
			}
			return &DownloadResult{Path: destPath, SizeBytes: info.Size()}, nil
		}
		if logger.Log != nil {
			logger.Log.Warn("vlm: provisioner: cached file SHA256 mismatch, re-downloading",
				"path", destPath, "got", got, "want", expectedSHA256)
		}
		if removeErr := os.Remove(destPath); removeErr != nil {
			return nil, fmt.Errorf("vlm: remove stale cached file: %w", removeErr)
		}
		// Also discard any stale partial so we restart from byte 0.
		if removeErr := os.Remove(destPath + ".partial"); removeErr != nil && !os.IsNotExist(removeErr) {
			return nil, fmt.Errorf("vlm: remove stale partial after hash mismatch: %w", removeErr)
		}
	}

	partialPath := destPath + ".partial"

	// Determine resume offset from any existing partial file.
	var resumeOffset int64
	if info, err := os.Stat(partialPath); err == nil {
		resumeOffset = info.Size()
		if logger.Log != nil {
			logger.Log.Debug("vlm: provisioner: resuming download",
				"partial", partialPath,
				"offset", resumeOffset,
			)
		}
	}

	start := time.Now()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(downloadStallTimeout, func() { cancel(errDownloadStalled) })
	defer stall.Stop()

	// Build the HTTP request, adding a Range header when resuming.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("vlm: build request: %w", err)
	}
	if resumeOffset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeOffset))
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(context.Cause(ctx), errDownloadStalled) {
			return nil, errDownloadStalled
		}
		return nil, fmt.Errorf("vlm: http get %q: %w", url, err)
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response body close

	// If server returned 200 (not 206 Partial Content), restart from scratch.
	if resp.StatusCode == http.StatusOK && resumeOffset > 0 {
		if logger.Log != nil {
			logger.Log.Debug("vlm: provisioner: server returned 200 instead of 206, restarting download")
		}
		resumeOffset = 0
		if err := os.Remove(partialPath); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("vlm: remove stale partial: %w", err)
		}
	}

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && resumeOffset > 0 {
		return nil, errStalePartial
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("vlm: unexpected HTTP status %d for %q", resp.StatusCode, url)
	}

	// Total size for progress reporting (-1 when unknown).
	var totalBytes int64 = -1
	if resp.ContentLength > 0 {
		totalBytes = resumeOffset + resp.ContentLength
	}

	// Open partial file for writing (append when resuming, create otherwise).
	flag := os.O_CREATE | os.O_WRONLY
	if resumeOffset > 0 {
		flag |= os.O_APPEND
	} else {
		flag |= os.O_TRUNC
	}

	f, err := os.OpenFile(partialPath, flag, 0o644)
	if err != nil {
		return nil, fmt.Errorf("vlm: open partial file: %w", err)
	}

	downloaded := resumeOffset
	buf := make([]byte, downloadChunkSize)

	for {
		if ctx.Err() != nil {
			_ = f.Close()
			return nil, context.Cause(ctx)
		}

		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(downloadStallTimeout)
			if _, writeErr := f.Write(buf[:n]); writeErr != nil {
				_ = f.Close()
				return nil, fmt.Errorf("vlm: write to partial file: %w", writeErr)
			}
			downloaded += int64(n)
			if progressFn != nil {
				progressFn(downloaded, totalBytes)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			if errors.Is(context.Cause(ctx), errDownloadStalled) {
				return nil, errDownloadStalled
			}
			return nil, fmt.Errorf("vlm: read response body: %w", readErr)
		}
	}

	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("vlm: close partial file: %w", err)
	}

	// SHA256 verification (skip only for documented stub values; see shouldSkipHashVerification).
	if !skipVerify {
		if logger.Log != nil {
			logger.Log.Debug("vlm: provisioner: verifying SHA256", "path", partialPath)
		}
		got, hashErr := fileSHA256(partialPath)
		if hashErr != nil {
			return nil, fmt.Errorf("vlm: sha256 hash failed: %w", hashErr)
		}
		if !strings.EqualFold(got, expectedSHA256) {
			_ = os.Remove(partialPath)
			if resumeOffset > 0 {
				return nil, fmt.Errorf("%w: got SHA256 %s, want %s", errStalePartial, got, expectedSHA256)
			}
			return nil, fmt.Errorf("vlm: SHA256 mismatch for %q: got %s, want %s", destPath, got, expectedSHA256)
		}
		if logger.Log != nil {
			logger.Log.Debug("vlm: provisioner: SHA256 verified", "hash", got)
		}
	}

	// Atomic rename from .partial to final destination.
	if err := os.Rename(partialPath, destPath); err != nil {
		return nil, fmt.Errorf("vlm: rename partial to final: %w", err)
	}

	info, err := os.Stat(destPath)
	if err != nil {
		return nil, fmt.Errorf("vlm: stat final file: %w", err)
	}

	elapsed := time.Since(start)
	if logger.Log != nil {
		logger.Log.Debug("vlm: provisioner: download complete",
			"path", destPath,
			"size_bytes", info.Size(),
			"duration_ms", elapsed.Milliseconds(),
		)
	}

	return &DownloadResult{
		Path:      destPath,
		SizeBytes: info.Size(),
		Duration:  elapsed,
	}, nil
}

// fileSHA256 returns the lowercase hex SHA256 digest of the file at path.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only file close

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
