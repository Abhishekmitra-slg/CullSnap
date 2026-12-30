package export

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/video"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ExportSelections copies selected photos to the destination directory.
// A file that fails is recorded in the result and the remaining files are still
// exported. An error is returned only when the destination itself is unusable, or when
// ctx ends, which leaves the files exported so far.
func ExportSelections(ctx context.Context, photos []model.Photo, destDir string) (model.ExportResult, error) {
	// Non-nil slices so the frontend always receives arrays instead of null.
	result := model.ExportResult{Exported: []string{}, Failures: []model.ExportFailure{}}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return result, fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Files are written here and renamed into place once complete, so a partial file
	// never appears under its final name, even if the app is killed mid-copy. Being
	// inside destDir keeps the rename on one filesystem.
	partialDir, err := os.MkdirTemp(destDir, ".cullsnap-partial-")
	if err != nil {
		return result, fmt.Errorf("failed to write to destination directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(partialDir); err != nil {
			logger.Log.Warn("export: failed to remove partial directory", "path", partialDir, "error", err)
		}
	}()

	for i := range photos {
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("export stopped after %d of %d files: %w", len(result.Exported), len(photos), err)
		}
		path := photos[i].Path
		if err := exportSingleFile(photos[i], destDir, partialDir); err != nil {
			logger.Log.Error("export: file failed", "path", path, "error", err)
			result.Failures = append(result.Failures, model.ExportFailure{Path: path, Reason: err.Error()})
			continue
		}
		result.Exported = append(result.Exported, path)
	}

	logger.Log.Debug("export: finished", "dest", destDir, "exported", len(result.Exported), "failed", len(result.Failures))
	return result, nil
}

// exportSingleFile writes one photo/video into partialDir and moves it into destDir
// once it is complete.
func exportSingleFile(p model.Photo, destDir, partialDir string) error {
	filename := filepath.Base(p.Path)
	partialPath := filepath.Join(partialDir, filename)

	if err := writeExport(p, partialPath); err != nil {
		// Free the space now: the remaining files may need it.
		if rmErr := os.Remove(partialPath); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			logger.Log.Warn("export: failed to remove partial file", "path", partialPath, "error", rmErr)
		}
		return err
	}

	// Done here so that copies and trimmed videos are treated alike, and before the
	// rename so the file never appears under its final name with the wrong date.
	// A failure is only logged: some drives refuse to set times, and a complete file
	// with today's date is better than no file.
	if err := keepModTime(p.Path, partialPath); err != nil {
		logger.Log.Warn("export: could not keep the original date", "path", p.Path, "error", err)
	}

	destPath, err := uniquePath(filepath.Join(destDir, filename))
	if err != nil {
		return err
	}
	if err := os.Rename(partialPath, destPath); err != nil {
		return fmt.Errorf("failed to move finished file into place: %w", err)
	}
	return nil
}

// keepModTime gives dst the modification time of src, which other apps use to put
// photos in order.
func keepModTime(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("failed to read source date: %w", err)
	}
	// The zero access time leaves that one as it is.
	if err := os.Chtimes(dst, time.Time{}, info.ModTime()); err != nil {
		return fmt.Errorf("failed to set file date: %w", err)
	}
	logger.Log.Debug("export: kept original date", "path", src, "modTime", info.ModTime())
	return nil
}

// writeExport writes the exported form of p, trimmed or copied as-is, to outPath.
func writeExport(p model.Photo, outPath string) error {
	isClippedVideo := p.IsVideo && (p.TrimStart > 0 || p.TrimEnd > 0)
	if isClippedVideo {
		if p.TrimEnd == 0 {
			p.TrimEnd = p.Duration
		}
		// If both start and end are 0, or end <= start, skip trimming and copy as-is.
		// This guards against Duration not being enriched yet.
		if p.TrimEnd > p.TrimStart {
			if err := video.TrimVideo(p.Path, outPath, p.TrimStart, p.TrimEnd); err != nil {
				return fmt.Errorf("failed to trim video: %w", err)
			}
			return nil
		}
		// Fall through to plain copy if trim range is invalid
	}

	srcFile, err := os.Open(p.Path)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer func() { _ = srcFile.Close() }() // read-only; Close error is safe to ignore

	destFile, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("failed to create destination file: %w", err)
	}

	if _, err := io.Copy(destFile, srcFile); err != nil {
		_ = destFile.Close() // best-effort close on copy failure
		return fmt.Errorf("failed to copy file: %w", err)
	}
	if err := destFile.Close(); err != nil {
		return fmt.Errorf("failed to finish writing file: %w", err)
	}
	return nil
}

// uniquePath appends a counter to the filename if it already exists.
func uniquePath(path string) (string, error) {
	ext := filepath.Ext(path)
	name := strings.TrimSuffix(filepath.Base(path), ext)
	dir := filepath.Dir(path)

	newPath := path
	for counter := 1; ; counter++ {
		_, err := os.Stat(newPath)
		if errors.Is(err, fs.ErrNotExist) {
			return newPath, nil
		}
		// Any other error (drive unplugged, name too long) would repeat for every
		// counter value, so looping on it would hang the export.
		if err != nil {
			return "", fmt.Errorf("failed to check destination file: %w", err)
		}
		newPath = filepath.Join(dir, fmt.Sprintf("%s_%d%s", name, counter, ext))
	}
}
