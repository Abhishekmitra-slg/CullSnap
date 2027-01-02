package analysis

import (
	"context"
	"cullsnap/internal/jobs"
	"cullsnap/internal/work"
)

// AIStepEvent is emitted during AI analysis to report progress on a step.
type AIStepEvent struct {
	Step      string `json:"step"`
	Current   int    `json:"current"`
	Total     int    `json:"total"`
	PhotoPath string `json:"photoPath,omitempty"`
}

type jobKey struct{}

// WithJob returns a context that carries the job of the analysis that runs with it.
func WithJob(ctx context.Context, job *jobs.Handle) context.Context {
	return context.WithValue(ctx, jobKey{}, job)
}

// JobOf returns the job of the analysis that runs with ctx, or nil.
func JobOf(ctx context.Context) *jobs.Handle {
	job, _ := ctx.Value(jobKey{}).(*jobs.Handle)
	return job
}

// Progress tells the window and the job of an analysis how far it is.
type Progress struct{ Work *work.Host }

// Step sends the event of a step.
func (p Progress) Step(ctx context.Context, name string, event AIStepEvent) {
	done, total := event.Current, event.Total
	switch {
	case event.Step == "clustering" || event.Step == "rank":
		done, total = 0, 0 // they count people and groups, the job counts photos
	case name == "ai:step-completed":
		done = total // the event leaves Current empty
	}
	JobOf(ctx).Progress(int64(done), int64(total), event.Step)
	p.Work.Emit(name, event)
}

// StepFailed reports a step that failed while the analysis goes on.
func (p Progress) StepFailed(ctx context.Context, step, message string) {
	JobOf(ctx).Problem(message)
	p.Work.Emit("ai:step-failed", map[string]interface{}{"step": step, "error": message})
}
