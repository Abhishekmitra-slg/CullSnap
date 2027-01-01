package export

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/video"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// copyData is replaced by tests to simulate a destination that fills up.
var copyData = io.Copy

// Shots copies the picked photos and videos to destDir, each with the files of its
// shot that options ask for. A shot's files arrive together or not at all, and a
// file that is there is never replaced. A shot is numbered if its name is taken,
// or if edit files could otherwise apply to another shot's photo.
//
// A failed shot is recorded in the result under each picked file, and the rest
// are exported. An error means the destination is unusable or ctx ended, which
// keeps the shots already exported. progress may be nil.
func Shots(ctx context.Context, photos []model.Photo, destDir string, options Options, progress func(model.ExportProgress)) (model.ExportResult, error) {
	// Non-nil slices so the frontend always receives arrays instead of null.
	result := model.ExportResult{Exported: []string{}, Failures: []model.ExportFailure{}}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return result, fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Files are written here and renamed into place once complete, so a partial file
	// never appears under its final name, even if the app is killed. Inside destDir
	// keeps the rename on one filesystem.
	partialDir, err := os.MkdirTemp(destDir, ".cullsnap-partial-")
	if err != nil {
		return result, fmt.Errorf("failed to write to destination directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(partialDir); err != nil {
			logger.Log.Warn("export: failed to remove partial directory", "path", partialDir, "error", err)
		}
	}()

	inDest, err := readOccupied(destDir)
	if err != nil {
		return result, err
	}
	units, err := plan(ctx, photos, options)
	if err != nil {
		return result, fmt.Errorf("export stopped before it began: %w", err)
	}
	var total model.ExportContents
	sizes := make([]int64, len(units))
	var done model.ExportProgress
	for i, u := range units {
		sizes[i] = u.count(&total)
		done.TotalBytes += sizes[i]
		done.TotalFiles += len(u.files)
	}
	report := func() {
		if progress != nil {
			progress(done)
		}
	}
	report()

	stopped := func(err error) error {
		return fmt.Errorf("export stopped after %d of %d files: %w", len(result.Exported), len(photos), err)
	}
	for i, u := range units {
		if err := ctx.Err(); err != nil {
			return result, stopped(err)
		}
		prefix := ""
		if options.DatePrefix && u.err == nil {
			prefix = u.datePrefix()
		}
		err := exportUnit(ctx, u, inDest, partialDir, prefix)
		if err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return result, stopped(err)
		}
		done.Photos += len(u.picked)
		done.Files += len(u.files)
		done.Bytes += sizes[i]
		if err != nil {
			logger.Log.Error("export: shot failed", "files", u.files, "error", err)
			for i := range u.picked {
				result.Failures = append(result.Failures, model.ExportFailure{Path: u.picked[i].Path, Reason: err.Error()})
			}
			report()
			continue
		}
		for i := range u.picked {
			result.Exported = append(result.Exported, u.picked[i].Path)
		}
		u.count(&result.Contents)
		report()
	}

	logger.Log.Debug("export: finished", "dest", destDir, "exported", len(result.Exported), "failed", len(result.Failures))
	return result, nil
}

// exportUnit writes one shot's files into partialDir and moves them into destDir
// once all are complete, each name with prefix before it.
func exportUnit(ctx context.Context, u *unit, inDest *occupied, partialDir, prefix string) (err error) {
	if u.err != nil {
		return u.err
	}
	// A directory of its own, so that names of different shots cannot meet; removed
	// right away, as the remaining shots may need the space.
	stageDir, err := os.MkdirTemp(partialDir, "shot-")
	if err != nil {
		return fmt.Errorf("failed to write to destination directory: %w", err)
	}
	defer func() {
		if rmErr := os.RemoveAll(stageDir); rmErr != nil {
			logger.Log.Warn("export: failed to remove partial files", "path", stageDir, "error", rmErr)
		}
	}()

	requests := make([]filemove.Move, 0, len(u.files))
	for i, path := range u.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Not the source's name: names differing only in case would be one file on some
		// destinations. The extension tells FFmpeg what to write.
		staged := filepath.Join(stageDir, strconv.Itoa(i)+filepath.Ext(path))
		if err := stage(u.trim(path), staged); err != nil {
			// Name the file if it is not the one that the user picked.
			if !slices.ContainsFunc(u.picked, func(p model.Photo) bool { return filepath.Clean(p.Path) == path }) {
				return fmt.Errorf("%s could not be copied: %w", filepath.Base(path), err)
			}
			return err
		}
		requests = append(requests, filemove.Move{OriginalPath: staged})
	}

	targets, err := inDest.free(u.files, prefix)
	if err != nil {
		return err
	}
	for i := range requests {
		requests[i].MovedPath = targets[i]
	}
	// Place still refuses to replace a file that appeared since the folder was read.
	moves, err := filemove.Place(requests)
	// Also after a failure: what could not be taken back is there.
	for _, move := range moves {
		inDest.add(filepath.Base(move.MovedPath))
	}
	if err != nil {
		return fmt.Errorf("failed to move finished files into place: %w", err)
	}
	return nil
}

// stage writes the exported form of p to outPath, with the original's date.
func stage(p model.Photo, outPath string) error {
	// Reading a pipe or a device would never end.
	info, err := os.Stat(p.Path)
	if err != nil {
		return fmt.Errorf("failed to read source file: %w", err)
	}
	if !imports.IsFile(p.Path, info.Mode()) {
		return errors.New("not a regular file")
	}
	if err := writeExport(p, outPath); err != nil {
		return err
	}
	// Before the rename, so the file never appears with the wrong date. A failure is
	// only logged: some drives refuse to set times, and a complete file with today's
	// date is better than none.
	if err := keepModTime(p.Path, outPath); err != nil {
		logger.Log.Warn("export: could not keep the original date", "path", p.Path, "error", err)
	}
	return nil
}

// keepModTime gives dst the modification time of src, which apps sort photos by.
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

func writeExport(p model.Photo, outPath string) error {
	isClippedVideo := p.IsVideo && (p.TrimStart > 0 || p.TrimEnd > 0)
	if isClippedVideo {
		if p.TrimEnd == 0 {
			p.TrimEnd = p.Duration
		}
		// An end at or before the start, such as a Duration not enriched yet, copies as is.
		if p.TrimEnd > p.TrimStart {
			if err := video.TrimVideo(p.Path, outPath, p.TrimStart, p.TrimEnd); err != nil {
				return fmt.Errorf("failed to trim video: %w", err)
			}
			return nil
		}
	}

	srcFile, err := os.Open(p.Path)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer func() { _ = srcFile.Close() }()

	destFile, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("failed to create destination file: %w", err)
	}

	if _, err := copyData(destFile, srcFile); err != nil {
		_ = destFile.Close()
		return fmt.Errorf("failed to copy file: %w", err)
	}
	if err := destFile.Close(); err != nil {
		return fmt.Errorf("failed to finish writing file: %w", err)
	}
	return nil
}
