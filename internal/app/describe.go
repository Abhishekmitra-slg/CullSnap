package app

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/describe"
	describeprovider "cullsnap/internal/describe/provider"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/safely"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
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

// maxDescribeAttempts is how often a photo that the model cannot describe is tried.
// Analysing the photo again starts over.
const maxDescribeAttempts = 3

// describing is who describes the photos of one run, and how.
type describing struct {
	by describe.Describer
	// source is who the results are by. Each step that has something to do
	// starts a run of it, which is part of the run partOf.
	source    trace.Source
	partOf    trace.By
	ledgerRun string
	photos    []model.Photo // to describe
	workers   int           // 1 for the local engine
	maxGroup  int           // most photos in one ranking
	// cached skips what was made with today's prompt and instructions. A paid run
	// decided with its estimate what to send, and sends all of that.
	cached       bool
	instructions string // the person's own, the same for the whole run
	// picture returns the path to hand over for a photo.
	picture func(path string) (string, error)
	// infer runs one request: for the local engine it notices that the person
	// stopped it in between.
	inferScore func(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error)
	inferRank  func(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error)
	// classify says what a failed request means.
	classify func(error) failureKind
	// saved is called after a description is stored; may be nil.
	saved func(by trace.By, folderPath string, row storage.VLMScoreRow)
	// group says whether a person is compared, and in which files; nil for any.
	group func(cluster storage.FaceCluster, photos []string) (paths []string, ok bool)
	// ranked is called after the ranking of a person is stored; may be nil.
	ranked func(label string)
	// skipRank leaves out a person whose ranking this run has made; may be nil.
	skipRank func(label string) bool
}

// failureKind is what a failed request means for the photo and the run.
type failureKind int

const (
	failPhoto   failureKind = iota // this photo cannot be described
	failSuspect                    // the request was refused as wrong: the photo's fault only if others work
	failSkip                       // says nothing about the photo
	failStop                       // no other photo can work now
)

// describeOutcome is what the describe step did.
type describeOutcome struct {
	described, tokens, cacheHits int
	failed                       []string // photos to count a failed try for
	unsaved                      int      // no description, for whatever reason
	stop                         error    // why the run stopped early, or nil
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

// describePhotos describes d.photos. It returns early when ctx ends.
func (a *App) describePhotos(ctx context.Context, folderPath string, d *describing) describeOutcome {
	var (
		mu       sync.Mutex
		out      describeOutcome
		suspects []string
		finished int
		next     int
	)
	total := len(d.photos)
	modelInfo := d.by.ProviderModelInfo()
	customHash := vlm.HashCustomInstructions(d.instructions)

	progress := func(path string) {
		mu.Lock()
		defer mu.Unlock()
		finished++
		a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
			Step: "describe", Current: finished, Total: total, PhotoPath: path,
		})
	}
	without := func(path string, kind failureKind) {
		mu.Lock()
		switch kind {
		case failPhoto:
			out.failed = append(out.failed, path)
		case failSuspect:
			suspects = append(suspects, path)
		}
		out.unsaved++
		mu.Unlock()
		progress(path)
	}
	// take returns the next photo, or nil if the step is over.
	take := func() *model.Photo {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil || out.stop != nil || next >= total {
			return nil
		}
		next++
		return &d.photos[next-1]
	}

	if total == 0 {
		return out
	}
	by, err := a.startRun(trace.RunDescribe, d.source, folderPath, d.ledgerRun, d.partOf)
	if err != nil {
		logger.Log.Error("app: descriptions are not recorded, so none are made", "folder", folderPath, "error", err)
		out.unsaved, out.stop = total, err
		return out
	}
	defer func() { a.endRun(ctx, by, stepOutcome(out.stop, out.unsaved), out.described) }()

	one := func(photo *model.Photo) {
		// Cache hit: previous score with matching prompt version AND custom
		// instructions hash means the LLM would produce the same result —
		// skip the call to save tokens.
		if d.cached {
			if cached, _ := a.store.GetVLMScore(photo.Path); cached != nil &&
				cached.PromptVersion == describe.PromptVersion &&
				cached.CustomInstructionsHash == customHash {
				mu.Lock()
				out.cacheHits++
				mu.Unlock()
				progress(photo.Path)
				return
			}
		}

		// Get ONNX scores for context injection.
		aiScore, _ := a.store.GetAIScore(photo.Path)
		var faceCount int
		var sharpness float64
		if aiScore != nil {
			faceCount = aiScore.FaceCount
			sharpness = aiScore.SharpnessScore
		}

		imagePath, err := d.picture(photo.Path)
		if err != nil {
			logger.Log.Warn("app: no image to describe", "path", photo.Path, "error", err)
			without(photo.Path, failPhoto)
			return
		}

		score, err := d.inferScore(ctx, describe.ScoreRequest{
			PhotoPath:          imagePath,
			FaceCount:          faceCount,
			Sharpness:          sharpness,
			TokenBudget:        vlmDescribeTokens,
			CustomInstructions: d.instructions,
		})
		if err != nil {
			if ctx.Err() != nil {
				return // The cancel stopped it, not the photo.
			}
			kind := d.classify(err)
			if kind == failStop {
				mu.Lock()
				first := out.stop == nil
				if first {
					out.stop = err
				}
				remaining := total - finished
				mu.Unlock()
				if first {
					logger.Log.Warn("app: photo description stopped, skipping the remaining photos",
						"remaining", remaining, "error", err)
				}
				return
			}
			logger.Log.Warn("app: VLM score failed for photo", "path", photo.Path, "error", err)
			without(photo.Path, kind)
			return
		}

		// The request worked, so the earlier refusals were about their photos.
		mu.Lock()
		out.failed = append(out.failed, suspects...)
		suspects = nil
		out.tokens += score.TokensUsed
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
		if err := a.store.SaveVLMScore(by, row); err != nil {
			logger.Log.Warn("app: failed to save photo description", "path", photo.Path, "error", err)
			without(photo.Path, failSkip)
			return
		}
		mu.Lock()
		out.described++
		mu.Unlock()
		if d.saved != nil {
			d.saved(by, folderPath, row)
		}
		a.emitDescribed(row)
		progress(photo.Path)
	}

	runWorkers(d.workers, "photo description", func() {
		for photo := take(); photo != nil; photo = take() {
			one(photo)
		}
	})

	// A run that stops because the requests themselves are refused says nothing
	// about the photos that were refused.
	var stop *describeprovider.StopError
	if !errors.As(out.stop, &stop) || stop.Reason != describeprovider.StopReason(llm.StopRefused) {
		out.failed = append(out.failed, suspects...)
	}
	return out
}

// emitDescribed sends a new description and the score it changes to the window.
func (a *App) emitDescribed(row storage.VLMScoreRow) {
	a.emitPhotoScored(row.PhotoPath)
	a.emit("ai:photo-described", VLMPhotoResult{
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

// recordDescribeFailures counts a failed try for each of these photos.
func (a *App) recordDescribeFailures(paths []string) {
	if len(paths) == 0 {
		return
	}
	if err := a.store.AddDescribeFailures(paths); err != nil {
		logger.Log.Warn("app: failed to record photos without a description", "error", err)
	}
}

// missingDescriptions counts the analysed photos of a folder without a description.
type missingDescriptions struct {
	retry   int // the next analysis tries them
	givenUp int // failed maxDescribeAttempts times
}

// photosToDescribe returns the photos in toScore, whose descriptions can be out of
// date, and every other photo that has no description yet.
func (a *App) photosToDescribe(folderPath string, photos, toScore []model.Photo) []model.Photo {
	scores, described, err := a.loadDescriptionState(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to look up missing descriptions", "folder", folderPath, "error", err)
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
		if ok && (scoredNow[path] || !described[path] && score.DescribeFailures < maxDescribeAttempts) {
			result = append(result, photos[i])
		}
	}
	logger.Log.Debug("app: photos to describe", "folder", folderPath, "count", len(result), "scoredNow", len(toScore))
	return result
}

// countMissingDescriptions counts what photosToDescribe would find next time.
func (a *App) countMissingDescriptions(folderPath string, photos []model.Photo) missingDescriptions {
	var missing missingDescriptions
	scores, described, err := a.loadDescriptionState(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to count missing descriptions", "folder", folderPath, "error", err)
		return missing
	}
	for i := range photos {
		score, ok := scores[photos[i].Path]
		switch {
		case !ok || described[photos[i].Path]:
		case score.DescribeFailures < maxDescribeAttempts:
			missing.retry++
		default:
			missing.givenUp++
		}
	}
	return missing
}

// loadDescriptionState returns the scores of a folder and which photos have a
// description, both by path.
func (a *App) loadDescriptionState(folderPath string) (scores map[string]storage.AIScore, described map[string]bool, err error) {
	scoreRows, err := a.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return nil, nil, fmt.Errorf("load scores: %w", err)
	}
	descriptions, err := a.store.GetVLMScoresForFolder(folderPath)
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

// emitVLMStepFailed tells the progress window that a step stopped early because
// there is no engine. err says why.
func (a *App) emitVLMStepFailed(ctx context.Context, step string, err error) {
	message := a.engine.SetupIssue()
	switch {
	case errors.Is(err, vlm.ErrEngineStopped):
		message = "The description model was stopped, so descriptions and rankings may be missing."
	case message == "":
		message = "The description model could not start, so descriptions and rankings may be missing."
	}
	a.failAIStep(ctx, step, message)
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

// localDescribing describes with the engine on this computer: one photo at a
// time, from the thumbnails.
func (a *App) localDescribing(photos []model.Photo, engineUsed *bool) *describing {
	m := a.engine.Manager()
	return &describing{
		by:       m,
		source:   localMaker(m.ProviderModelInfo()),
		photos:   photos,
		workers:  1,
		maxGroup: 5,
		cached:   true,
		// Snapshot custom instructions once per run so the cache key, the LLM
		// input, and the saved row all agree even if the user edits the suffix
		// mid-analysis.
		instructions: m.CustomInstructions(),
		picture:      a.engine.ImagePath,
		inferScore: func(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error) {
			return inferForAnalysis(m, engineUsed, func() (*describe.VLMScore, error) {
				return m.ScorePhoto(ctx, req)
			})
		},
		inferRank: func(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
			return inferForAnalysis(m, engineUsed, func() (*describe.RankingResult, error) {
				return m.RankPhotos(ctx, req)
			})
		},
		classify: func(err error) failureKind {
			if engineGone(err) {
				a.engine.NoteSetupIssue(err)
				return failStop
			}
			return failPhoto
		},
		group: func(cluster storage.FaceCluster, _ []string) ([]string, bool) {
			return nil, cluster.PhotoCount >= 2 && cluster.PhotoCount <= 5 // Only rank groups of 2-5 photos.
		},
	}
}

// runVLMStage4 scores individual photos via the VLM, selecting top-N by ONNX score.
// It returns false when the engine could not start, so later stages can be skipped.
func (a *App) runVLMStage4(ctx context.Context, folderPath string, photos []model.Photo, plan vlm.ExecutionPlan, engineUsed *bool, partOf trace.By) (described int, engineOK bool) {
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
			aiScore, _ := a.analysis.Score(p.Path)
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
		logger.Log.Info("app: VLM adaptive threshold applied", "original", len(photos), "selected", len(vlmPhotos))
	}

	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "describe", Total: len(vlmPhotos)})
	logger.Log.Info("app: VLM Stage 4 starting", "photos", len(vlmPhotos))

	d := a.localDescribing(vlmPhotos, engineUsed)
	d.partOf = partOf
	modelInfo := d.by.ProviderModelInfo()
	stage4Start := time.Now()
	out := a.describePhotos(ctx, folderPath, d)
	engineOK = out.stop == nil
	// Counted only if the engine worked, because an engine that keeps failing says
	// nothing about the photos.
	if engineOK {
		defer a.recordDescribeFailures(out.failed)
	}
	// Before a stopped run is left: what it described was used all the same.
	if out.described > 0 {
		_ = a.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage4",
			TokensOutput: out.tokens,
			PhotoCount:   out.described,
		})
		a.usageChanged()
	}
	if ctx.Err() != nil {
		return out.described, engineOK
	}

	if engineOK {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "describe", Total: len(vlmPhotos)})
	} else {
		a.emitVLMStepFailed(ctx, "describe", out.stop)
	}
	stage4Elapsed := time.Since(stage4Start)
	logger.Log.Info("app: VLM Stage 4 complete",
		"photos", len(vlmPhotos),
		"scored", out.described,
		"cacheHits", out.cacheHits,
		"elapsed", stage4Elapsed,
	)

	// Persist calibration data for future time estimates.
	if out.described > 0 {
		msPerPhoto := int(stage4Elapsed.Milliseconds()) / len(vlmPhotos)
		key := vlm.CalibrationKey(plan.HardwareTier, modelInfo.Backend, modelInfo.Name)
		_ = a.store.SetConfig(key, strconv.Itoa(msPerPhoto))
	}
	return out.described, engineOK
}
