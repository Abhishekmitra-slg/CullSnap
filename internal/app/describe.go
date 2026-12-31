package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// maxDescribeAttempts is how often a photo that the model cannot describe is tried.
// Analysing the photo again starts over.
const maxDescribeAttempts = 3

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
	message := a.vlmSetupIssue()
	switch {
	case errors.Is(err, vlm.ErrEngineStopped):
		message = "The photo description engine was stopped, so descriptions and rankings may be missing."
	case message == "":
		message = "The photo description engine could not start, so descriptions and rankings may be missing."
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

// runVLMStage4 scores individual photos via the VLM, selecting top-N by ONNX score.
// It returns false when the engine could not start, so later stages can be skipped.
func (a *App) runVLMStage4(ctx context.Context, folderPath string, photos []model.Photo, plan vlm.ExecutionPlan, engineUsed *bool) (described int, engineOK bool) {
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
			aiScore, _ := a.aiScore(p.Path)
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

	modelInfo := a.vlmManager.ProviderModelInfo()
	// Snapshot custom instructions + hash once per run so the cache key, the
	// LLM input, and the saved row all agree even if the user edits the
	// suffix mid-analysis.
	customInstructions := a.vlmManager.CustomInstructions()
	customHash := vlm.HashCustomInstructions(customInstructions)
	stage4Start := time.Now()
	var totalTokens int
	var scoredCount int
	var cacheHits int
	engineOK = true
	var engineErr error

	// Counted only if the engine worked, because an engine that keeps failing says
	// nothing about the photos.
	var failedPhotos []string
	defer func() {
		if !engineOK || len(failedPhotos) == 0 {
			return
		}
		if err := a.store.AddDescribeFailures(failedPhotos); err != nil {
			logger.Log.Warn("app: failed to record photos without a description", "error", err)
		}
	}()

	for i := range vlmPhotos {
		photo := &vlmPhotos[i]
		if ctx.Err() != nil {
			return scoredCount, engineOK
		}

		// Cache hit: previous score with matching prompt version AND custom
		// instructions hash means the LLM would produce the same result —
		// skip the call to save tokens.
		if cached, _ := a.store.GetVLMScore(photo.Path); cached != nil &&
			cached.PromptVersion == vlm.PromptVersion &&
			cached.CustomInstructionsHash == customHash {
			cacheHits++
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "describe", Current: i + 1, Total: len(vlmPhotos), PhotoPath: photo.Path,
			})
			continue
		}

		// Get ONNX scores for context injection.
		aiScore, _ := a.store.GetAIScore(photo.Path)
		var faceCount int
		var sharpness float64
		if aiScore != nil {
			faceCount = aiScore.FaceCount
			sharpness = aiScore.SharpnessScore
		}

		imagePath, err := a.vlmImagePath(photo.Path)
		if err != nil {
			logger.Log.Warn("app: no image to describe", "path", photo.Path, "error", err)
			failedPhotos = append(failedPhotos, photo.Path)
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "describe", Current: i + 1, Total: len(vlmPhotos), PhotoPath: photo.Path,
			})
			continue
		}

		req := vlm.ScoreRequest{
			PhotoPath:          imagePath,
			FaceCount:          faceCount,
			Sharpness:          sharpness,
			TokenBudget:        vlmDescribeTokens,
			CustomInstructions: customInstructions,
		}

		score, err := inferForAnalysis(a.vlmManager, engineUsed, func() (*vlm.VLMScore, error) {
			return a.vlmManager.ScorePhoto(ctx, req)
		})
		if err != nil {
			if ctx.Err() != nil {
				return scoredCount, engineOK // The cancel stopped it, not the photo.
			}
			if engineGone(err) {
				a.noteVLMSetupIssue(err)
				logger.Log.Warn("app: VLM engine unavailable or stopped, skipping remaining photos",
					"remaining", len(vlmPhotos)-i, "error", err)
				engineOK = false
				engineErr = err
				break
			}
			failedPhotos = append(failedPhotos, photo.Path)
			logger.Log.Warn("app: VLM score failed for photo", "path", photo.Path, "error", err)
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "describe", Current: i + 1, Total: len(vlmPhotos), PhotoPath: photo.Path,
			})
			continue
		}

		totalTokens += score.TokensUsed

		// Save to DB.
		if err := a.store.SaveVLMScore(storage.VLMScoreRow{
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
			PromptVersion:          vlm.PromptVersion,
			CustomInstructionsHash: customHash,
		}); err != nil {
			logger.Log.Warn("app: failed to save photo description", "path", photo.Path, "error", err)
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "describe", Current: i + 1, Total: len(vlmPhotos), PhotoPath: photo.Path,
			})
			continue
		}
		scoredCount++

		// Emit per-photo result.
		a.emitPhotoScored(photo.Path)
		a.emit("ai:photo-described", VLMPhotoResult{
			PhotoPath:   photo.Path,
			Aesthetic:   score.Aesthetic,
			Composition: score.Composition,
			SceneType:   score.SceneType,
			Explanation: score.Explanation,
		})
		a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
			Step: "describe", Current: i + 1, Total: len(vlmPhotos), PhotoPath: photo.Path,
		})
	}

	if engineOK {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "describe", Total: len(vlmPhotos)})
	} else {
		a.emitVLMStepFailed(ctx, "describe", engineErr)
	}
	stage4Elapsed := time.Since(stage4Start)
	logger.Log.Info("app: VLM Stage 4 complete",
		"photos", len(vlmPhotos),
		"scored", scoredCount,
		"cacheHits", cacheHits,
		"elapsed", stage4Elapsed,
	)

	// Persist calibration data for future time estimates.
	if scoredCount > 0 {
		msPerPhoto := int(stage4Elapsed.Milliseconds()) / len(vlmPhotos)
		key := vlm.CalibrationKey(plan.HardwareTier, modelInfo.Backend, modelInfo.Name)
		_ = a.store.SetConfig(key, strconv.Itoa(msPerPhoto))
	}

	// Record token usage.
	if scoredCount > 0 {
		_ = a.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage4",
			TokensOutput: totalTokens,
			PhotoCount:   scoredCount,
		})
	}
	return scoredCount, engineOK
}
