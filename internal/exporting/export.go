// Package exporting copies the shots the person chose into a folder, and says
// beforehand what that would write and where. It keeps nothing of its own: the
// destination of the last export and what was exported are in the database.
package exporting

import (
	"context"
	"cullsnap/internal/export"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/ratings"
	"cullsnap/internal/trace"
	"cullsnap/internal/work"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// JobExport is the kind of job of this package. The window names and orders it.
const JobExport = "export"

const unitPhotos = "photos"

// ProgressEvent carries a model.ExportProgress to the window.
const ProgressEvent = "export-progress"

// Store is what the service needs of the database.
type Store interface {
	Person() (trace.By, error)
	MarkExported(by trace.By, path, destination string) error
	GetConfig(key string) (string, error)
	SetConfig(key, value string) error
}

// RatingWriter is what an export needs of the rating files. The .xmp files are
// copied with their photos, so they have to hold the latest stars first.
type RatingWriter interface {
	WriteWaiting(ctx context.Context)
	DriveStalled(dir string) bool
}

// Deps is what the service is built from.
type Deps struct {
	Store   Store
	Ratings RatingWriter
	Locks   *photofiles.Locks
	Jobs    *jobs.List
	Host    *work.Host
}

// Service exports photos.
type Service struct {
	store   Store
	ratings RatingWriter
	locks   *photofiles.Locks
	jobs    *jobs.List
	host    *work.Host
}

// New returns the service. Every field of d has to be set.
func New(d Deps) *Service {
	return &Service{store: d.Store, ratings: d.Ratings, locks: d.Locks, jobs: d.Jobs, host: d.Host}
}

// userError is shown to the person as it stands, so it is written as a sentence.
type userError string

func (e userError) Error() string { return string(e) }

// UserMessage marks the error as one to show as it is.
func (e userError) UserMessage() string { return string(e) }

// Export copies specified photos/videos to a destination directory inside a specific
// subfolder, with the files of their shots that the options ask for. The options are
// passed in, not read from the settings, so that the export is what the window showed.
// Files that fail are listed in the result. An export leaves every pick as it was.
// The export can be stopped as a job, which is not an error: the result then says so and
// lists what arrived. An error is returned only when the export could not run at all, or
// was cut short by quitting, which ends appCtx.
func (s *Service) Export(appCtx context.Context, photos []model.Photo, destDir, folderName string, options model.ExportOptions) (result model.ExportResult, err error) {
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
	s.rememberDestination(destDir)

	ctx, stop := context.WithCancel(appCtx)
	defer stop()
	job := s.jobs.Start(JobExport, photofiles.CommonDir(photos), unitPhotos, stop)
	defer job.Finish(ctx, &err)
	job.Progress(0, int64(len(photos)), "")

	// So that no edit file or move changes a shot halfway through its copy.
	if waitErr := s.locks.Files.LockContext(ctx); waitErr != nil {
		if appCtx.Err() == nil {
			logger.Log.Info("export: stopped while waiting for the files")
			result.Stopped = true
			return result, nil
		}
		return result, fmt.Errorf("failed to wait for the files: %w", waitErr)
	}
	defer s.locks.Files.Unlock()
	// The export copies .xmp files, so they must hold the latest stars first.
	s.ratings.WriteWaiting(ctx)
	// A write that has not returned can still change an .xmp file halfway through
	// its copy, so nothing is copied, as nothing is moved.
	if s.stalled(photos) {
		// A stop also ends the wait for a write that hangs, and stays a stop.
		if appCtx.Err() != nil {
			return result, fmt.Errorf("failed to write the waiting ratings: %w", appCtx.Err())
		}
		if ctx.Err() != nil {
			logger.Log.Info("export: stopped while waiting for the ratings", "dest", sessionDir)
			result.Stopped = true
			return result, nil
		}
		logger.Log.Debug("export: refused, a drive does not answer", "dest", sessionDir)
		return result, ratings.ErrDriveNotAnswering
	}
	result, exportErr := export.Shots(ctx, photos, sessionDir, options, func(progress model.ExportProgress) {
		job.Progress(int64(progress.Photos), int64(len(photos)), "")
		s.host.Emit(ProgressEvent, progress)
	})
	job.Progress(int64(len(result.Exported)), int64(len(photos)), "")
	if len(result.Failures) > 0 {
		job.ReportFailures(ctx, len(result.Exported), countedPhotos(len(result.Failures))+" could not be exported.")
	}

	// Also for an export that was cut short: these files are already on disk.
	s.markExported(result.Exported, sessionDir)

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

// Estimate returns how many files of each kind, and how many bytes, an export of
// these photos with these options would write. Nothing is written.
func (s *Service) Estimate(ctx context.Context, paths []string, options model.ExportOptions) (model.ExportContents, error) {
	photos := make([]model.Photo, 0, len(paths))
	for _, path := range paths {
		photos = append(photos, model.Photo{Path: path})
	}
	return export.Estimate(ctx, photos, options)
}

// stalled says whether a rating file beside one of these photos is still being
// written on a drive that does not answer.
func (s *Service) stalled(photos []model.Photo) bool {
	return slices.ContainsFunc(photos, func(p model.Photo) bool {
		return s.ratings.DriveStalled(filepath.Dir(p.Path))
	})
}

// markExported records that photos arrived in an export. Their picks stay: the two
// are separate marks. A bookkeeping error is logged rather than reported as a failed
// export, because the files are there.
func (s *Service) markExported(paths []string, destination string) {
	by, err := s.store.Person()
	if err != nil {
		logger.Log.Warn("export: failed to mark files exported", "error", err)
		return
	}
	for _, path := range paths {
		if err := s.store.MarkExported(by, path, destination); err != nil {
			logger.Log.Warn("export: failed to mark file exported", "path", path, "error", err)
		}
	}
}

// countedPhotos is "1 photo" or "n photos".
func countedPhotos(n int) string {
	if n == 1 {
		return "1 photo"
	}
	return fmt.Sprintf("%d photos", n)
}
