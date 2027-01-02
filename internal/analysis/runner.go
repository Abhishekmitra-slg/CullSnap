package analysis

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/paths"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"cullsnap/internal/work"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// JobAnalysis and JobAIModels are the kinds of the jobs of a Runner.
const (
	JobAnalysis = "analysis"
	JobAIModels = "ai-models-download"
)

const unitPhotos = "photos"

// RunStore is what running an analysis needs of the database.
type RunStore interface {
	Recorder
	Person() (trace.By, error)
	CullSnap() (trace.By, error)
	GetConfig(key string) (string, error)
	SetConfig(key, value string) error
	GetAIScore(photoPath string) (*storage.AIScore, error)
	GetAIScoresForFolder(folderPath string) ([]storage.AIScore, error)
	SaveAIScore(by trace.By, score *storage.AIScore) error
	GetFaceDetections(photoPath string) ([]storage.FaceDetection, error)
	ReplaceFaceDetections(by trace.By, photoPath string, faces []storage.FaceDetection, eyesClosed int) error
	DeleteVLMDataForPhoto(by trace.By, photoPath string, why trace.Why) error
	DeleteAIDataForPhoto(by trace.By, photoPath string, why trace.Why) error
	OutdateAIData(by trace.By, folderPath string, forgetPeople bool, local storage.LocalDescriptions) error
}

// PaidRun is the part of an analysis that a provider does, which the caller
// has had confirmed.
type PaidRun interface {
	// Register is called before the analysis starts. cancel ends it.
	Register(cancel context.CancelFunc)
	// Prepare marks what the run replaces.
	Prepare() error
	// DescribeOnly reports that the models of this computer can't work.
	DescribeOnly() bool
	// Describe describes and compares the photos, as part of the run partOf. It
	// returns how many got a description, for how many people photos were
	// compared, what is left and the photos sent.
	Describe(ctx context.Context, folderPath string, partOf trace.By) (described, compared int, missing MissingDescriptions, sent []model.Photo)
	// Result says what Describe used.
	Result() *AIPaidResult
	// End is called when the analysis is over, also one that never started.
	End(job *jobs.Handle)
}

// RunnerDeps is what a Runner is built from.
type RunnerDeps struct {
	Work  *work.Host
	Store RunStore
	Jobs  *jobs.List
	// Layout returns where models and runtimes are kept.
	Layout func() (paths.Layout, error)
	// Thumbs returns the thumbnail cache, or nil before there is one.
	Thumbs       func() *cullImage.ThumbCache
	Engine       *Engine
	Results      *Service
	Descriptions *Descriptions
	// CloudActive reports whether the person chose a provider to describe photos.
	CloudActive func() bool
	// Blocked says why no analysis may start now, or returns nil.
	Blocked func() error
}

// Runner analyzes the photos of a folder with CullSnap's own models, and owns
// those that score them.
type Runner struct {
	progress     Progress
	work         *work.Host
	store        RunStore
	jobs         *jobs.List
	layout       func() (paths.Layout, error)
	thumbs       func() *cullImage.ThumbCache
	engine       *Engine
	results      *Service
	descriptions *Descriptions
	cloudActive  func() bool
	blocked      func() error

	// registry and pipeline are set at startup, before any work begins.
	registry *scoring.Registry
	pipeline *scoring.Pipeline

	mu      sync.Mutex
	cancel  context.CancelFunc
	running atomic.Int32 // includes cancelled runs that are still winding down
}

// NewRunner returns the runner. It has no models until Start or Use.
func NewRunner(d RunnerDeps) *Runner {
	return &Runner{
		progress: Progress{d.Work}, work: d.Work, store: d.Store, jobs: d.Jobs, layout: d.Layout,
		thumbs: d.Thumbs, engine: d.Engine, results: d.Results, descriptions: d.Descriptions,
		cloudActive: d.CloudActive, blocked: d.Blocked,
	}
}

// Running reports whether an analysis is under way or still winding down.
func (r *Runner) Running() bool { return r.running.Load() > 0 }

// ErrBusy means that an analysis runs, or is still winding down.
var ErrBusy = errors.New("an analysis is running")

// Begin runs the analysis of a folder as a job, and stops one that runs. paid is
// the confirmed run that describes its photos, or nil.
func (r *Runner) Begin(folderPath string, paid PaidRun) error {
	_, err := r.begin(folderPath, paid, false)
	return err
}

// BeginIdle is Begin on this computer only, for a caller that must never stop
// an analysis of the person's: while one runs it is ErrBusy. stop ends this one
// and reports whether it still ran.
func (r *Runner) BeginIdle(folderPath string) (stop func() bool, err error) {
	return r.begin(folderPath, nil, true)
}

func (r *Runner) begin(folderPath string, paid PaidRun, onlyIdle bool) (stop func() bool, err error) {
	if err := r.count(); err != nil {
		return nil, err
	}

	r.mu.Lock()
	// This one is counted already. One that counts itself after this look waits for
	// the lock, and then stops this one: the person's comes first.
	if onlyIdle && r.running.Load() > 1 {
		r.mu.Unlock()
		r.running.Add(-1)
		return nil, ErrBusy
	}
	if r.cancel != nil {
		r.cancel()
	}
	ctx, cancel := context.WithCancel(r.work.Context())
	r.cancel = cancel
	r.mu.Unlock()

	logger.Log.Info("analysis: starting AI analysis", "folder", folderPath, "cloud", paid != nil)
	job := r.jobs.Start(JobAnalysis, folderPath, unitPhotos, cancel)
	job.AllowPause() // scores and descriptions are kept, and a new run skips them
	ctx = WithJob(ctx, job)
	if paid != nil {
		paid.Register(cancel)
	}
	end := func() {
		if paid != nil {
			paid.End(job)
		}
	}

	var over atomic.Bool
	started := r.work.Go("AI analysis", func(context.Context) {
		defer r.running.Add(-1)
		defer over.Store(true)
		defer cancel()
		defer job.Finish(ctx, nil)
		// Before the job ends, so that a paused run can be continued once it shows.
		defer end()
		r.Run(ctx, folderPath, paid)
	}, func(error) {
		// The progress window only closes on an event.
		r.work.Emit("ai:error", map[string]interface{}{
			"step":  "scoring",
			"error": "The analysis stopped because of an unexpected error. Details are in the log",
		})
	})
	if !started {
		end()
		job.End(context.Canceled)
		r.running.Add(-1)
		cancel()
		return nil, work.ErrShuttingDown
	}
	return func() bool {
		if over.Load() {
			return false
		}
		cancel()
		return true
	}, nil
}

// count adds a running analysis, unless one may not start now. It counts before
// it asks, so that whoever blocks it sees it or is seen by it.
func (r *Runner) count() error {
	r.running.Add(1)
	if err := r.blocked(); err != nil {
		r.running.Add(-1)
		return err
	}
	return nil
}

// Cancel cancels any in-progress AI analysis.
func (r *Runner) Cancel() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		logger.Log.Info("analysis: cancelling AI analysis")
		r.cancel()
		r.cancel = nil
	}
}

// Run analyzes a folder and returns when it is done: it scans the photos, scores
// them, groups the faces and describes them. ctx carries the job, see WithJob.
func (r *Runner) Run(ctx context.Context, folderPath string, paid PaidRun) {
	start := time.Now()
	if paid != nil {
		if err := paid.Prepare(); err != nil {
			logger.Log.Error("analysis: the paid run could not start", "folder", folderPath, "error", err)
			r.fail(ctx, "scanning", "The analysis could not start. Details are in the log")
			return
		}
	}
	// With a provider chosen, only a confirmed run describes photos, and it uses
	// that provider. The engine on this computer stays out.
	withCloud := paid != nil || r.cloudActive()
	// Without the models of this computer, such a run only describes: nothing is
	// scored or grouped, and what is stored of both stays.
	describeOnly := paid != nil && paid.DescribeOnly()

	// Step 1: Scan directory for photos.
	r.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "scanning", Total: 0})
	photos, err := scanner.ScanDirectory(folderPath)
	if err != nil {
		logger.Log.Error("analysis: AI analysis scan failed", "error", err)
		r.fail(ctx, "scanning", fmt.Sprintf("Scan failed: %v", err))
		return
	}
	total := len(photos)
	if total == 0 {
		logger.Log.Info("analysis: no photos found for AI analysis", "folder", folderPath)
		r.fail(ctx, "scanning", "No photos found in this folder")
		return
	}
	r.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "scanning", Total: total})
	logger.Log.Info("analysis: AI analysis scanning complete", "photos", total)

	// Step 2: Filter already-scored photos.
	r.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "filtering", Total: total})
	var toScore []model.Photo
	for i := range photos {
		if ctx.Err() != nil {
			// The progress window only closes out on an event, so never return silently.
			logger.Log.Info("analysis: AI analysis cancelled during filtering")
			r.fail(ctx, "filtering", "Analysis cancelled")
			return
		}
		if !describeOnly && r.needsAnalysis(photos[i].Path) {
			toScore = append(toScore, photos[i])
		}
	}
	r.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "filtering", Total: len(toScore)})
	logger.Log.Info("analysis: AI analysis filtering complete", "toScore", len(toScore), "skipped", total-len(toScore))

	if ctx.Err() != nil {
		// Grouping replaces the stored groups, so it must not start while the app closes.
		r.fail(ctx, "filtering", "Analysis cancelled")
		return
	}

	var scored, faces, clusterCount int
	// The run of the models that score and group, as part of which a description
	// is made. Without them there is none.
	var scoring trace.By
	if !describeOnly {
		var models string
		if r.pipeline != nil {
			models = r.pipeline.Provider()
		}
		if scoring, err = StartRun(r.store, trace.RunScore, OwnMaker(models), folderPath, "", trace.By{}); err != nil {
			logger.Log.Error("analysis: the analysis is not recorded, so it does not start", "folder", folderPath, "error", err)
			r.fail(ctx, "scanning", "The analysis could not start. Details are in the log")
			return
		}
		outcome := trace.OutcomeFailed
		if len(toScore) > 0 {
			var ok bool
			if scored, faces, ok = r.scorePhotos(ctx, scoring, toScore, total-len(toScore)); !ok {
				EndRun(ctx, r.store, scoring, outcome, scored)
				return
			}
		}

		// Step 4: Cluster faces.
		clusterCount = r.groupFaces(ctx, scoring, folderPath)
		outcome = trace.OutcomeDone
		if scored < len(toScore) {
			outcome = trace.OutcomePartial
		}
		EndRun(ctx, r.store, scoring, outcome, scored)
	} else if by, err := r.store.CullSnap(); err != nil {
		logger.Log.Warn("analysis: outdated comparisons stay", "error", err)
	} else {
		r.results.RemoveOutdatedRankings(by, folderPath)
	}

	// A model that was set up but no longer works must not look like a run
	// without descriptions; never having chosen one is fine.
	if issue := r.engine.SetupIssue(); issue != "" && !withCloud {
		r.progress.StepFailed(ctx, "describe", issue)
	}

	worked := toScore
	described, compared := 0, 0
	var missing MissingDescriptions
	var used *AIPaidResult
	if paid != nil {
		var sent []model.Photo
		described, compared, missing, sent = paid.Describe(ctx, folderPath, scoring)
		used = paid.Result()
		if len(toScore) == 0 {
			worked = sent
		}
	} else if !withCloud && r.engine.CanDescribe() {
		// Not only the photos scored now: an earlier run may have been cancelled, or
		// its engine may have failed, before every photo was described.
		toDescribe := r.descriptions.ToDescribe(folderPath, photos, toScore)
		if len(toScore) == 0 {
			worked = toDescribe
		}
		plan := vlm.BuildExecutionPlan(len(toDescribe), r.engine.Tier())

		// Step 5: VLM Stage 4 — Individual photo scoring.
		engineOK := true
		engineUsed := false // by either step, see inferForAnalysis
		if plan.VLMEnabled && len(toDescribe) > 0 {
			described, engineOK = r.descriptions.DescribeHere(ctx, folderPath, toDescribe, plan, &engineUsed, scoring)
		}

		// Step 6: VLM Stage 5 — Pairwise ranking. People are ranked across the whole
		// folder, so its size decides. Skipped after an engine failure, since another
		// start would block again.
		folderPlan := vlm.BuildExecutionPlan(total, r.engine.Tier())
		if engineOK && ctx.Err() == nil && folderPlan.Stage5Count > 0 {
			compared = r.descriptions.RankHere(ctx, folderPath, &engineUsed, scoring)
		}
		if plan.VLMEnabled {
			missing = r.descriptions.CountMissing(folderPath, photos)
		}
	}

	// Only now, because descriptions change the scores.
	topPhoto, topScore := r.results.BestPhoto(worked)

	elapsed := time.Since(start).Milliseconds()
	cancelled := ctx.Err() != nil
	if !cancelled {
		JobOf(ctx).Progress(int64(total), int64(total), "")
	}
	r.work.Emit("ai:complete", AICompleteEvent{
		Scored:        scored,
		Faces:         faces,
		Clusters:      clusterCount,
		ElapsedMs:     elapsed,
		TopPhoto:      topPhoto,
		TopScore:      topScore,
		Cancelled:     cancelled,
		Described:     described,
		Compared:      compared,
		Undescribed:   missing.Retry,
		Undescribable: missing.GivenUp,
		Paid:          used,
	})
	logger.Log.Info("analysis: AI analysis ended",
		"folder", folderPath,
		"cancelled", cancelled,
		"scored", scored,
		"faces", faces,
		"clusters", clusterCount,
		"described", described,
		"undescribed", missing.Retry,
		"undescribable", missing.GivenUp,
		"elapsedMs", elapsed,
	)
}

// groupFaces groups the faces of a folder by person and says how it went.
func (r *Runner) groupFaces(ctx context.Context, by trace.By, folderPath string) int {
	r.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "clustering", Total: 0})
	clusterCount := r.results.ClusterFaces(by, folderPath)
	r.results.RemoveOutdatedRankings(by, folderPath)
	if r.recognitionDamaged() {
		logger.Log.Warn("analysis: people were not recognised, because the model could not be loaded")
		r.progress.StepFailed(ctx, "clustering", "New faces could not be grouped by person, because the face model could not be loaded. Download the models again in Settings under AI, which replaces damaged files")
	} else {
		r.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "clustering", Total: clusterCount})
	}
	return clusterCount
}

// scorePhotos runs the ONNX models on photos and returns how many worked and how
// many faces they have. skipped is the number of photos in the folder that already
// had a score. ok is false if the run ended here, which the frontend knows by then;
// the counts then say what was saved before it ended.
func (r *Runner) scorePhotos(ctx context.Context, by trace.By, toScore []model.Photo, skipped int) (photoCount, faceCount int, ok bool) {
	// Step 3: Score photos with worker pool.
	r.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "scoring", Current: skipped, Total: skipped + len(toScore)})

	numWorkers := workerCount()
	var scored int64
	var processed int64
	var failed int64
	var totalFaces int64

	work := make(chan int, len(toScore))
	for i := range toScore {
		work <- i
	}
	close(work)

	var wg sync.WaitGroup
	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range work {
				if ctx.Err() != nil {
					return
				}
				// A photo that makes a decoder or model panic only loses its own score.
				var saved bool
				panicked := safely.Do("photo scoring", func() error {
					saved = r.scoreAndSavePhoto(ctx, by, toScore[idx].Path, &scored, &totalFaces)
					return nil
				})
				// A pause or stop cut this photo off. The next run does it, so it is
				// neither a failure nor progress.
				if !saved && ctx.Err() != nil {
					return
				}
				// A video without a thumbnail has nothing to analyse, which is no failure.
				if panicked != nil || (!saved && !toScore[idx].IsVideo) {
					atomic.AddInt64(&failed, 1)
				}
				// Count every attempt, not only successes: photos that cannot be
				// decoded would otherwise leave the progress bar stuck.
				r.progress.Step(ctx, "ai:step-progress", AIStepEvent{
					Step:      "scoring",
					Current:   skipped + int(atomic.AddInt64(&processed, 1)),
					Total:     skipped + len(toScore),
					PhotoPath: toScore[idx].Path,
				})
			}
		}()
	}
	wg.Wait()
	// The engine that describes photos needs this memory next.
	r.pipeline.Unload()

	if ctx.Err() != nil {
		logger.Log.Info("analysis: AI analysis cancelled during scoring")
		r.fail(ctx, "scoring", "Analysis cancelled")
		return int(scored), int(totalFaces), false
	}

	message, stop := scoringFailure(int(failed), int(scored), skipped)
	if stop {
		logger.Log.Error("analysis: no photo could be analysed", "photos", len(toScore))
		r.fail(ctx, "scoring", message)
		return int(scored), int(totalFaces), false
	}
	if message != "" {
		logger.Log.Warn("analysis: some photos could not be analysed", "failed", failed, "total", len(toScore))
		r.progress.StepFailed(ctx, "scoring", message)
	} else {
		r.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "scoring", Total: int(scored)})
	}
	logger.Log.Info("analysis: AI scoring phase complete", "scored", scored, "faces", totalFaces, "total", len(toScore))
	return int(scored), int(totalFaces), true
}

// AICompleteEvent is emitted when AI analysis finishes successfully.
type AICompleteEvent struct {
	Scored    int     `json:"scored"`
	Faces     int     `json:"faces"`
	Clusters  int     `json:"clusters"`
	ElapsedMs int64   `json:"elapsedMs"`
	TopPhoto  string  `json:"topPhoto"`
	TopScore  float64 `json:"topScore"`
	Cancelled bool    `json:"cancelled"`
	// Described is the number of photos that got a description in this run.
	Described int `json:"described"`
	// Compared is the number of people whose photos were put in order in this run.
	Compared int `json:"compared"`
	// Undescribed photos have no description yet, and the next analysis tries them.
	Undescribed int `json:"undescribed"`
	// Undescribable photos failed too often to be tried again.
	Undescribable int `json:"undescribable"`
	// Paid is set for a run that sent photos to a provider.
	Paid *AIPaidResult `json:"paid,omitempty"`
}

// AIPaidResult is what one start or continuation of a paid run used.
type AIPaidResult struct {
	Priced      bool    `json:"priced"` // false: tokens count, not dollars
	SpentUSD    float64 `json:"spentUSD"`
	SpentTokens int64   `json:"spentTokens"`
	Limit       string  `json:"limit"` // "run" or "month" if it stopped there, else ""
	Left        int     `json:"left"`  // photos of the run still without a description
}

// fail ends an analysis early. The progress window closes on the event, and the
// job ends with the same message.
func (r *Runner) fail(ctx context.Context, step, message string) {
	var err error = shownError(message)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	JobOf(ctx).End(err)
	r.work.Emit("ai:error", map[string]interface{}{"step": step, "error": message})
}

// shownError is an error whose words are meant for the person.
type shownError string

func (e shownError) Error() string       { return string(e) }
func (e shownError) UserMessage() string { return string(e) }
