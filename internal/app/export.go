package app

import (
	"context"
	"cullsnap/internal/export"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// exportProgressEvent carries a model.ExportProgress to the window.
const exportProgressEvent = "export-progress"

// ExportPhotos copies specified photos/videos to a destination directory inside a specific
// subfolder, with the files of their shots that the options ask for. The options are
// passed in, not read from the settings, so that the export is what the window showed.
// Files that fail are listed in the result. An export leaves every pick as it was.
// The export can be stopped as a job, which is not an error: the result then says so and
// lists what arrived. An error is returned only when the export could not run at all, or
// was cut short by quitting.
func (a *App) ExportPhotos(photos []model.Photo, destDir string, folderName string, options model.ExportOptions) (result model.ExportResult, err error) {
	appCtx, end, err := a.begin("export")
	if err != nil {
		return model.ExportResult{}, err
	}
	defer end(&err)
	// A destination that is gone, such as an unplugged drive, is not created again:
	// the files would end up on whatever disk now holds that path.
	if !isDir(destDir) {
		return model.ExportResult{}, userError("The destination folder can't be found: " + destDir)
	}
	if folderName == "" {
		timestamp := time.Now().Format("20060102_150405")
		folderName = fmt.Sprintf("Session_%s", timestamp)
	}
	sessionDir := filepath.Join(destDir, folderName)
	a.rememberExportDestination(destDir)

	ctx, stop := context.WithCancel(appCtx)
	defer stop()
	job := a.jobs.Start(jobExport, photosDir(photos), unitPhotos, stop)
	defer job.Finish(ctx, &err)
	job.Progress(0, int64(len(photos)), "")

	// So that no edit file or move changes a shot halfway through its copy.
	if waitErr := a.locks.Files.LockContext(ctx); waitErr != nil {
		if appCtx.Err() == nil {
			logger.Log.Info("export: stopped while waiting for the files")
			result.Stopped = true
			return result, nil
		}
		return result, fmt.Errorf("failed to wait for the files: %w", waitErr)
	}
	defer a.locks.Files.Unlock()
	// The export copies .xmp files, so they must hold the latest stars first.
	a.ratings.WriteWaiting(ctx)
	result, exportErr := export.Shots(ctx, photos, sessionDir, options, func(progress model.ExportProgress) {
		job.Progress(int64(progress.Photos), int64(len(photos)), "")
		a.emit(exportProgressEvent, progress)
	})
	job.Progress(int64(len(result.Exported)), int64(len(photos)), "")
	if len(result.Failures) > 0 {
		reportFailures(ctx, job, len(result.Exported), countedPhotos(len(result.Failures))+" could not be exported.")
	}

	// Also for an export that was cut short: these files are already on disk.
	markExported(a.store, result.Exported, sessionDir)

	if errors.Is(exportErr, context.Canceled) && appCtx.Err() == nil {
		logger.Log.Info("export: stopped by the user", "dest", sessionDir, "exported", len(result.Exported))
		result.Stopped = true
		return result, nil
	}
	if exportErr != nil {
		logger.Log.Error("export: did not finish", "dest", sessionDir, "exported", len(result.Exported), "error", exportErr)
	}
	if exportErr == nil {
		logger.Log.Info("export: completed", "dest", sessionDir, "exported", len(result.Exported), "failed", len(result.Failures))
	}
	return result, exportErr
}

// EstimateExport returns how many files of each kind, and how many bytes, an export of
// these photos with these options would write. Nothing is written.
func (a *App) EstimateExport(paths []string, options model.ExportOptions) (contents model.ExportContents, err error) {
	ctx, end, err := a.begin("export estimate")
	if err != nil {
		return model.ExportContents{}, err
	}
	defer end(&err)

	photos := make([]model.Photo, 0, len(paths))
	for _, path := range paths {
		photos = append(photos, model.Photo{Path: path})
	}
	return export.Estimate(ctx, photos, options)
}

// markExported records that photos arrived in an export. Their picks stay: the two
// are separate marks. A bookkeeping error is logged rather than reported as a failed
// export, because the files are there.
func markExported(store *storage.SQLiteStore, paths []string, destination string) {
	by, err := store.Person()
	if err != nil {
		logger.Log.Warn("export: failed to mark files exported", "error", err)
		return
	}
	for _, path := range paths {
		if err := store.MarkExported(by, path, destination); err != nil {
			logger.Log.Warn("export: failed to mark file exported", "path", path, "error", err)
		}
	}
}
