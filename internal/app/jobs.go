package app

import (
	"context"
	"cullsnap/internal/jobs"
	"cullsnap/internal/model"
	"path/filepath"
	"strings"
)

// The kinds of work in the list of jobs. The window names and orders them.
const (
	jobScan          = "scan"
	jobThumbnails    = "thumbnails"
	jobDuplicates    = "duplicates"
	jobDuplicateMove = "duplicate-move"
	jobDuplicateUndo = "duplicate-undo"
	jobRejects       = "rejects"
	jobRejectsUndo   = "rejects-undo"
	jobAnalysis      = "analysis"
	jobExport        = "export"
	jobImport        = "import"
	jobCloudDownload = "cloud-download"
	jobImportsMove   = "imports-move"
	jobFFmpeg        = "ffmpeg-download"
	jobAIModels      = "ai-models-download"
	jobVLMModel      = "vlm-model-download"
	jobDates         = "dates"
)

const (
	unitPhotos = "photos"
	unitBytes  = "bytes"
)

// jobsEvent carries the whole list of jobs to the window.
const jobsEvent = "jobs-changed"

// watchJobs sends the list to the window when it changes. It is not a method,
// because Wails lets the window call every exported one.
func watchJobs(a *App) {
	a.jobs.Notify = func(list []jobs.Job) { a.emit(jobsEvent, list) }
}

// GetJobs returns the running work and the last finished one. The window calls it
// once at its start, because it can miss the events sent before it listened.
func (a *App) GetJobs() []jobs.Job {
	return a.jobs.Jobs()
}

// StopJob asks a job to stop. It does nothing for work that can't be stopped.
func (a *App) StopJob(id int64) {
	a.jobs.Stop(id)
}

// PauseJob asks a job to stop in a way that is meant to be continued, which the
// window does by starting the work again. It does nothing for work that would lose
// what it has done.
func (a *App) PauseJob(id int64) {
	a.jobs.Pause(id)
}

type analysisJobKey struct{}

// analysisJob returns the job of the analysis that runs with ctx, or nil.
func analysisJob(ctx context.Context) *jobs.Handle {
	job, _ := ctx.Value(analysisJobKey{}).(*jobs.Handle)
	return job
}

// emitAIStep tells the window and the job of the analysis how far it is.
func (a *App) emitAIStep(ctx context.Context, name string, event AIStepEvent) {
	done, total := event.Current, event.Total
	switch {
	case event.Step == "clustering" || event.Step == "rank":
		done, total = 0, 0 // they count people and groups, the job counts photos
	case name == "ai:step-completed":
		done = total // the event leaves Current empty
	}
	analysisJob(ctx).Progress(int64(done), int64(total), event.Step)
	a.emit(name, event)
}

// failAnalysis ends an analysis early. The progress window closes on the event, and
// the job ends with the same message.
func (a *App) failAnalysis(ctx context.Context, step, message string) {
	var err error = userError(message)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	analysisJob(ctx).End(err)
	a.emit("ai:error", map[string]interface{}{"step": step, "error": message})
}

// failAIStep reports a step that failed while the analysis goes on.
func (a *App) failAIStep(ctx context.Context, step, message string) {
	analysisJob(ctx).Problem(message)
	a.emit("ai:step-failed", map[string]interface{}{"step": step, "error": message})
}

// reportFailures records that some or all of a job's items failed. With nothing
// that worked the job has failed, otherwise it is partly done. After a cancel, the
// deferred Finish decides, so that it isn't reported as a failure.
func reportFailures(ctx context.Context, job *jobs.Handle, succeeded int, message string) {
	if succeeded == 0 && ctx.Err() == nil {
		job.End(userError(message))
		return
	}
	job.Problem(message)
}

// photosDir returns the folder that holds all of these photos, or "" if there is
// none. A folder is read with its subfolders, so the first photo's is not enough.
func photosDir(photos []model.Photo) string {
	if len(photos) == 0 {
		return ""
	}
	dir := filepath.Dir(photos[0].Path)
	for i := range photos {
		for !isWithin(photos[i].Path, dir) {
			parent := filepath.Dir(dir)
			if parent == dir {
				return ""
			}
			dir = parent
		}
	}
	return dir
}

// isWithin reports whether path is below dir.
func isWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
