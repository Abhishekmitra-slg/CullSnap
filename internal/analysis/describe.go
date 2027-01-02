package analysis

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/safely"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"cullsnap/internal/work"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Response limits. A typical description needs about 120 tokens and a ranking
// of five photos about 260; a reply that is cut off is not valid JSON and loses
// the whole result, so both leave ample room.
const (
	vlmDescribeTokens = 512
	vlmRankTokens     = 1024
)

// MaxDescribeAttempts is how often a photo that the model cannot describe is tried.
// Analysing the photo again starts over.
const MaxDescribeAttempts = 3

// DescriptionStore is what describing and ranking need of the database.
type DescriptionStore interface {
	Recorder
	GetAIScore(photoPath string) (*storage.AIScore, error)
	GetAIScoresForFolder(folderPath string) ([]storage.AIScore, error)
	GetVLMScore(photoPath string) (*storage.VLMScoreRow, error)
	GetVLMScoresForFolder(folderPath string) ([]storage.VLMScoreRow, error)
	SaveVLMScore(by trace.By, row storage.VLMScoreRow) error
	AddDescribeFailures(paths []string) error
	GetFaceClusters(folderPath string) ([]storage.FaceCluster, error)
	GetFaceClusterPhotos(folderPath string) (map[int64][]string, error)
	GetFaceDetectionsForCluster(clusterID int64) ([]storage.FaceDetection, error)
	GetVLMRankingsForFolder(folderPath string) ([]storage.VLMRankingGroupRow, error)
	SaveVLMRanking(by trace.By, group storage.VLMRankingGroupRow) error
	KeepVLMRanking(folderPath, groupLabel string, promptVersion int, instructionsHash string) error
	RecordTokenUsage(usage storage.TokenUsageRow) error
	SetConfig(key, value string) error
}

// DescriptionDeps is what Descriptions is built from.
type DescriptionDeps struct {
	Work    *work.Host
	Store   DescriptionStore
	Engine  *Engine
	Results *Service
	// UsageChanged tells that more AI was used.
	UsageChanged func()
}

// Descriptions describes photos and compares those of each person, with the
// engine on this computer or with whoever a Describing names.
type Descriptions struct {
	progress     Progress
	work         *work.Host
	store        DescriptionStore
	engine       *Engine
	results      *Service
	usageChanged func()
}

// NewDescriptions returns the service. Every field of d has to be set.
func NewDescriptions(d DescriptionDeps) *Descriptions {
	return &Descriptions{
		progress: Progress{d.Work}, work: d.Work, store: d.Store, engine: d.Engine,
		results: d.Results, usageChanged: d.UsageChanged,
	}
}

// Describing is who describes the photos of one run, and how.
type Describing struct {
	By describe.Describer
	// Source is who the results are by. Each step that has something to do
	// starts a run of it, which is part of the run PartOf.
	Source    trace.Source
	PartOf    trace.By
	LedgerRun string
	Photos    []model.Photo // to describe
	Workers   int           // 1 for the local engine
	MaxGroup  int           // most photos in one ranking
	// Cached skips what was made with today's prompt and instructions. A paid run
	// decided with its estimate what to send, and sends all of that.
	Cached       bool
	Instructions string // the person's own, the same for the whole run
	// Picture returns the path to hand over for a photo.
	Picture func(path string) (string, error)
	// InferScore and InferRank run one request: for the local engine it notices that the person
	// stopped it in between.
	InferScore func(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error)
	InferRank  func(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error)
	// Classify says what a failed request means.
	Classify func(error) FailureKind
	// Saved is called after a description is stored; may be nil.
	Saved func(by trace.By, folderPath string, row storage.VLMScoreRow)
	// Group says whether a person is compared, and in which files; nil for any.
	Group func(cluster storage.FaceCluster, photos []string) (paths []string, ok bool)
	// Ranked is called after the ranking of a person is stored; may be nil.
	Ranked func(label string)
	// SkipRank leaves out a person whose ranking this run has made; may be nil.
	SkipRank func(label string) bool
	// Refused reports that a run stopped because the requests themselves are
	// refused; may be nil.
	Refused func(stop error) bool
}

// FailureKind is what a failed request means for the photo and the run.
type FailureKind int

const (
	FailPhoto   FailureKind = iota // this photo cannot be described
	FailSuspect                    // the request was refused as wrong: the photo's fault only if others work
	FailSkip                       // says nothing about the photo
	FailStop                       // no other photo can work now
)

// DescribeOutcome is what the describe step did.
type DescribeOutcome struct {
	Described, Tokens, CacheHits int
	Failed                       []string // photos to count a failed try for
	Unsaved                      int      // no description, for whatever reason
	Stop                         error    // why the run stopped early, or nil
}

// stepOutcome says how a step that describes or compares ended.
func stepOutcome(stop error, unsaved int) trace.Outcome {
	switch {
	case errors.Is(stop, budget.ErrLimit):
		return trace.OutcomeLimit
	case stop != nil:
		return trace.OutcomeFailed
	case unsaved > 0:
		return trace.OutcomePartial
	default:
		return trace.OutcomeDone
	}
}

// Describe describes d.Photos. It returns early when ctx ends.
func (w *Descriptions) Describe(ctx context.Context, folderPath string, d *Describing) DescribeOutcome {
	var (
		mu       sync.Mutex
		out      DescribeOutcome
		suspects []string
		finished int
		next     int
	)
	total := len(d.Photos)
	modelInfo := d.By.ProviderModelInfo()
	customHash := vlm.HashCustomInstructions(d.Instructions)

	progress := func(path string) {
		mu.Lock()
		defer mu.Unlock()
		finished++
		w.progress.Step(ctx, "ai:step-progress", AIStepEvent{
			Step: "describe", Current: finished, Total: total, PhotoPath: path,
		})
	}
	without := func(path string, kind FailureKind) {
		mu.Lock()
		switch kind {
		case FailPhoto:
			out.Failed = append(out.Failed, path)
		case FailSuspect:
			suspects = append(suspects, path)
		}
		out.Unsaved++
		mu.Unlock()
		// A request that never got through, as when a program is not running, says
		// nothing about the photo, so the count the person watches stays put.
		if kind != FailSkip {
			progress(path)
		}
	}
	// take returns the next photo, or nil if the step is over.
	take := func() *model.Photo {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil || out.Stop != nil || next >= total {
			return nil
		}
		next++
		return &d.Photos[next-1]
	}

	if total == 0 {
		return out
	}
	by, err := StartRun(w.store, trace.RunDescribe, d.Source, folderPath, d.LedgerRun, d.PartOf)
	if err != nil {
		logger.Log.Error("analysis: descriptions are not recorded, so none are made", "folder", folderPath, "error", err)
		out.Unsaved, out.Stop = total, err
		return out
	}
	defer func() { EndRun(ctx, w.store, by, stepOutcome(out.Stop, out.Unsaved), out.Described) }()

	one := func(photo *model.Photo) {
		// Cache hit: previous score with matching prompt version AND custom
		// instructions hash means the LLM would produce the same result —
		// skip the call to save tokens.
		if d.Cached {
			if cached, _ := w.store.GetVLMScore(photo.Path); cached != nil &&
				cached.PromptVersion == describe.PromptVersion &&
				cached.CustomInstructionsHash == customHash {
				mu.Lock()
				out.CacheHits++
				mu.Unlock()
				progress(photo.Path)
				return
			}
		}

		// Get ONNX scores for context injection.
		aiScore, _ := w.store.GetAIScore(photo.Path)
		var faceCount int
		var sharpness float64
		if aiScore != nil {
			faceCount = aiScore.FaceCount
			sharpness = aiScore.SharpnessScore
		}

		imagePath, err := d.Picture(photo.Path)
		if err != nil {
			logger.Log.Warn("analysis: no image to describe", "path", photo.Path, "error", err)
			without(photo.Path, FailPhoto)
			return
		}

		score, err := d.InferScore(ctx, describe.ScoreRequest{
			PhotoPath:          imagePath,
			FaceCount:          faceCount,
			Sharpness:          sharpness,
			TokenBudget:        vlmDescribeTokens,
			CustomInstructions: d.Instructions,
		})
		if err != nil {
			if ctx.Err() != nil {
				return // The cancel stopped it, not the photo.
			}
			kind := d.Classify(err)
			if kind == FailStop {
				mu.Lock()
				first := out.Stop == nil
				if first {
					out.Stop = err
				}
				remaining := total - finished
				mu.Unlock()
				if first {
					logger.Log.Warn("analysis: photo description stopped, skipping the remaining photos",
						"remaining", remaining, "error", err)
				}
				return
			}
			logger.Log.Warn("analysis: VLM score failed for photo", "path", photo.Path, "error", err)
			without(photo.Path, kind)
			return
		}

		// The request worked, so the earlier refusals were about their photos.
		mu.Lock()
		out.Failed = append(out.Failed, suspects...)
		suspects = nil
		out.Tokens += score.TokensUsed
		mu.Unlock()

		row := storage.VLMScoreRow{
			PhotoPath:              photo.Path,
			FolderPath:             folderPath,
			Aesthetic:              score.Aesthetic,
			Composition:            score.Composition,
			Expression:             score.Expression,
			TechnicalQual:          score.TechnicalQual,
			SceneType:              score.SceneType,
			Issues:                 mustMarshalJSON(score.Issues),
			Explanation:            score.Explanation,
			TokensUsed:             score.TokensUsed,
			ModelName:              modelInfo.Name,
			ModelVariant:           modelInfo.Variant,
			Backend:                modelInfo.Backend,
			PromptVersion:          describe.PromptVersion,
			CustomInstructionsHash: customHash,
		}
		if err := w.store.SaveVLMScore(by, row); err != nil {
			logger.Log.Warn("analysis: failed to save photo description", "path", photo.Path, "error", err)
			without(photo.Path, FailSkip)
			progress(photo.Path) // the request was answered, so the photo is finished with
			return
		}
		mu.Lock()
		out.Described++
		mu.Unlock()
		if d.Saved != nil {
			d.Saved(by, folderPath, row)
		}
		w.EmitDescribed(row)
		progress(photo.Path)
	}

	runWorkers(d.Workers, "photo description", func() {
		for photo := take(); photo != nil; photo = take() {
			one(photo)
		}
	})

	// A run that stops because the requests themselves are refused says nothing
	// about the photos that were refused.
	if d.Refused == nil || !d.Refused(out.Stop) {
		out.Failed = append(out.Failed, suspects...)
	}
	return out
}

// EmitDescribed sends a new description and the score it changes to the window.
func (w *Descriptions) EmitDescribed(row storage.VLMScoreRow) {
	w.EmitScored(row.PhotoPath)
	w.work.Emit("ai:photo-described", VLMPhotoResult{
		PhotoPath:   row.PhotoPath,
		Aesthetic:   row.Aesthetic,
		Composition: row.Composition,
		SceneType:   row.SceneType,
		Explanation: row.Explanation,
	})
}

// runWorkers runs work in that many goroutines and waits for them. A panic ends
// one worker, not the app.
func runWorkers(workers int, what string, work func()) {
	if workers <= 1 {
		work()
		return
	}
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = safely.Do(what, func() error { //nolint:errcheck // Do logs the panic
				work()
				return nil
			})
		}()
	}
	wg.Wait()
}

// RecordFailures counts a failed try for each of these photos.
func (w *Descriptions) RecordFailures(paths []string) {
	if len(paths) == 0 {
		return
	}
	if err := w.store.AddDescribeFailures(paths); err != nil {
		logger.Log.Warn("analysis: failed to record photos without a description", "error", err)
	}
}

// MissingDescriptions counts the analysed photos of a folder without a description.
type MissingDescriptions struct {
	Retry   int // the next analysis tries them
	GivenUp int // failed MaxDescribeAttempts times
}

// ToDescribe returns the photos in toScore, whose descriptions can be out of
// date, and every other photo that has no description yet.
func (w *Descriptions) ToDescribe(folderPath string, photos, toScore []model.Photo) []model.Photo {
	scores, described, err := w.loadState(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to look up missing descriptions", "folder", folderPath, "error", err)
		return toScore
	}
	scoredNow := make(map[string]bool, len(toScore))
	for i := range toScore {
		scoredNow[toScore[i].Path] = true
	}
	var result []model.Photo
	for i := range photos {
		path := photos[i].Path
		score, ok := scores[path]
		if ok && (scoredNow[path] || !described[path] && score.DescribeFailures < MaxDescribeAttempts) {
			result = append(result, photos[i])
		}
	}
	logger.Log.Debug("analysis: photos to describe", "folder", folderPath, "count", len(result), "scoredNow", len(toScore))
	return result
}

// CountMissing counts what ToDescribe would find next time.
func (w *Descriptions) CountMissing(folderPath string, photos []model.Photo) MissingDescriptions {
	var missing MissingDescriptions
	scores, described, err := w.loadState(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to count missing descriptions", "folder", folderPath, "error", err)
		return missing
	}
	for i := range photos {
		score, ok := scores[photos[i].Path]
		switch {
		case !ok || described[photos[i].Path]:
		case score.DescribeFailures < MaxDescribeAttempts:
			missing.Retry++
		default:
			missing.GivenUp++
		}
	}
	return missing
}

// loadState returns the scores of a folder and which photos have a
// description, both by path.
func (w *Descriptions) loadState(folderPath string) (scores map[string]storage.AIScore, described map[string]bool, err error) {
	scoreRows, err := w.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return nil, nil, fmt.Errorf("load scores: %w", err)
	}
	descriptions, err := w.store.GetVLMScoresForFolder(folderPath)
	if err != nil {
		return nil, nil, fmt.Errorf("load descriptions: %w", err)
	}
	scores = make(map[string]storage.AIScore, len(scoreRows))
	for i := range scoreRows {
		scores[scoreRows[i].PhotoPath] = scoreRows[i]
	}
	described = make(map[string]bool, len(descriptions))
	for i := range descriptions {
		described[descriptions[i].PhotoPath] = true
	}
	return scores, described, nil
}

// stepStopped tells the progress window that a step stopped early because
// there is no engine. err says why.
func (w *Descriptions) stepStopped(ctx context.Context, step string, err error) {
	message := w.engine.SetupIssue()
	switch {
	case errors.Is(err, vlm.ErrEngineStopped):
		message = "The description model was stopped, so descriptions and rankings may be missing."
	case message == "":
		message = "The description model could not start, so descriptions and rankings may be missing."
	}
	w.progress.StepFailed(ctx, step, message)
}

// inferForAnalysis runs one request of an analysis. used says whether the analysis
// used the engine before. If it is off by then, the user stopped it in between, and
// the request must not start it again. The idle time-out is much longer than the
// work between two requests.
func inferForAnalysis[T any](m *vlm.Manager, used *bool, request func() (*T, error)) (*T, error) {
	if *used && m.State() == vlm.StateOff {
		return nil, vlm.ErrEngineStopped
	}
	result, err := request()
	*used = *used || err == nil
	return result, err
}

// engineGone reports whether trying the next photo is pointless.
func engineGone(err error) bool {
	return errors.Is(err, vlm.ErrEngineUnavailable) || errors.Is(err, vlm.ErrEngineStopped)
}

// local describes with the engine on this computer: one photo at a
// time, from the thumbnails.
func (w *Descriptions) local(photos []model.Photo, engineUsed *bool) *Describing {
	m := w.engine.Manager()
	return &Describing{
		By:       m,
		Source:   localMaker(m.ProviderModelInfo()),
		Photos:   photos,
		Workers:  1,
		MaxGroup: 5,
		Cached:   true,
		// Snapshot custom instructions once per run so the cache key, the LLM
		// input, and the saved row all agree even if the user edits the suffix
		// mid-analysis.
		Instructions: m.CustomInstructions(),
		Picture:      w.engine.ImagePath,
		InferScore: func(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error) {
			return inferForAnalysis(m, engineUsed, func() (*describe.VLMScore, error) {
				return m.ScorePhoto(ctx, req)
			})
		},
		InferRank: func(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
			return inferForAnalysis(m, engineUsed, func() (*describe.RankingResult, error) {
				return m.RankPhotos(ctx, req)
			})
		},
		Classify: func(err error) FailureKind {
			if engineGone(err) {
				w.engine.NoteSetupIssue(err)
				return FailStop
			}
			return FailPhoto
		},
		Group: func(cluster storage.FaceCluster, _ []string) ([]string, bool) {
			return nil, cluster.PhotoCount >= 2 && cluster.PhotoCount <= 5 // Only rank groups of 2-5 photos.
		},
	}
}

// DescribeHere scores individual photos via the VLM, selecting top-N by ONNX score.
// It returns false when the engine could not start, so later stages can be skipped.
func (w *Descriptions) DescribeHere(ctx context.Context, folderPath string, photos []model.Photo, plan vlm.ExecutionPlan, engineUsed *bool, partOf trace.By) (described int, engineOK bool) {
	// Adaptive threshold: only send top N photos to VLM based on ONNX scores.
	vlmPhotos := photos
	if plan.Stage4Count > 0 && plan.Stage4Count < len(photos) {
		type scoredPhoto struct {
			photo model.Photo
			score float64
		}
		sp := make([]scoredPhoto, 0, len(photos))
		for i := range photos {
			p := &photos[i]
			aiScore, _ := w.results.Score(p.Path)
			var s float64
			if aiScore != nil {
				s = aiScore.OverallScore
			}
			sp = append(sp, scoredPhoto{photo: *p, score: s})
		}
		sort.Slice(sp, func(i, j int) bool { return sp[i].score > sp[j].score })
		vlmPhotos = make([]model.Photo, plan.Stage4Count)
		for i := 0; i < plan.Stage4Count; i++ {
			vlmPhotos[i] = sp[i].photo
		}
		logger.Log.Info("analysis: VLM adaptive threshold applied", "original", len(photos), "selected", len(vlmPhotos))
	}

	w.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "describe", Total: len(vlmPhotos)})
	logger.Log.Info("analysis: VLM Stage 4 starting", "photos", len(vlmPhotos))

	d := w.local(vlmPhotos, engineUsed)
	d.PartOf = partOf
	modelInfo := d.By.ProviderModelInfo()
	stage4Start := time.Now()
	out := w.Describe(ctx, folderPath, d)
	engineOK = out.Stop == nil
	// Counted only if the engine worked, because an engine that keeps failing says
	// nothing about the photos.
	if engineOK {
		defer w.RecordFailures(out.Failed)
	}
	// Before a stopped run is left: what it described was used all the same.
	if out.Described > 0 {
		_ = w.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage4",
			TokensOutput: out.Tokens,
			PhotoCount:   out.Described,
		})
		w.usageChanged()
	}
	if ctx.Err() != nil {
		return out.Described, engineOK
	}

	if engineOK {
		w.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "describe", Total: len(vlmPhotos)})
	} else {
		w.stepStopped(ctx, "describe", out.Stop)
	}
	stage4Elapsed := time.Since(stage4Start)
	logger.Log.Info("analysis: VLM Stage 4 complete",
		"photos", len(vlmPhotos),
		"scored", out.Described,
		"cacheHits", out.CacheHits,
		"elapsed", stage4Elapsed,
	)

	// Persist calibration data for future time estimates.
	if out.Described > 0 {
		msPerPhoto := int(stage4Elapsed.Milliseconds()) / len(vlmPhotos)
		key := vlm.CalibrationKey(plan.HardwareTier, modelInfo.Backend, modelInfo.Name)
		_ = w.store.SetConfig(key, strconv.Itoa(msPerPhoto))
	}
	return out.Described, engineOK
}

// Undescribed returns the scored photos of a folder that have no description
// but would get one. It is empty where photos can't be described.
func (w *Descriptions) Undescribed(folderPath string) []string {
	if !w.engine.CanDescribe() {
		return nil
	}
	scores, described, err := w.loadState(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to look up missing descriptions", "folder", folderPath, "error", err)
		return nil
	}
	var paths []string
	for path := range scores {
		if !described[path] && scores[path].DescribeFailures < MaxDescribeAttempts {
			paths = append(paths, path)
		}
	}
	if !vlm.BuildExecutionPlan(len(paths), w.engine.Tier()).VLMEnabled {
		return nil
	}
	sort.Strings(paths)
	return paths
}

// EmitScored sends the current overall score of a photo to the frontend.
func (w *Descriptions) EmitScored(photoPath string) {
	score, err := w.results.Score(photoPath)
	if err != nil || score == nil {
		logger.Log.Warn("analysis: no score to show", "path", photoPath, "error", err)
		return
	}
	w.work.Emit("ai:photo-scored", map[string]interface{}{
		"path":      photoPath,
		"score":     score.OverallScore,
		"faceCount": score.FaceCount,
	})
}

// mustMarshalJSON marshals v to JSON, returning "[]" on error.
func mustMarshalJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// VLMPhotoResult is emitted per-photo during VLM Stage 4.
type VLMPhotoResult struct {
	PhotoPath   string  `json:"photoPath"`
	Aesthetic   float64 `json:"aesthetic"`
	Composition float64 `json:"composition"`
	SceneType   string  `json:"sceneType"`
	Explanation string  `json:"explanation"`
}
