package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/exporting"
	"cullsnap/internal/jobs"
	"cullsnap/internal/model"
	"cullsnap/internal/moves"
	"cullsnap/internal/photofiles"
)

// The kinds of work in the list of jobs. The window names and orders them.
const (
	jobScan             = "scan"
	jobThumbnails       = "thumbnails"
	jobDuplicates       = moves.JobDuplicates
	jobDuplicateMove    = moves.JobDuplicateMove
	jobDuplicateUndo    = moves.JobDuplicateUndo
	jobRejects          = moves.JobRejects
	jobRejectsUndo      = moves.JobRejectsUndo
	jobAnalysis         = "analysis"
	jobExport           = exporting.JobExport
	jobImport           = "import"
	jobCloudDownload    = "cloud-download"
	jobImportsMove      = "imports-move"
	jobFFmpeg           = "ffmpeg-download"
	jobAIModels         = "ai-models-download"
	jobVLMModel         = analysis.JobVLMModel
	jobDates            = "dates"
	jobAssistant        = "assistant"
	jobAssistantInstall = "assistant-install"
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

// failAnalysis ends an analysis early. The progress window closes on the event, and
// the job ends with the same message.
func (a *App) failAnalysis(ctx context.Context, step, message string) {
	var err error = userError(message)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	analysis.JobOf(ctx).End(err)
	a.emit("ai:error", map[string]interface{}{"step": step, "error": message})
}

// progress reports the steps of an analysis.
func (a *App) progress() analysis.Progress { return analysis.Progress{Work: &a.work} }

// photosDir returns the folder that holds all of these photos, or "" if there is
// none.
func photosDir(photos []model.Photo) string { return photofiles.CommonDir(photos) }
