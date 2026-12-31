package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
)

// runVLMStage5 ranks photos within face clusters using the VLM.
func (a *App) runVLMStage5(ctx context.Context, folderPath string, engineUsed *bool) {
	clusters, err := a.store.GetFaceClusters(folderPath)
	if err != nil || len(clusters) == 0 {
		logger.Log.Debug("app: VLM Stage 5 skipped — no clusters")
		return
	}

	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "rank", Total: len(clusters)})
	logger.Log.Info("app: VLM Stage 5 starting", "groups", len(clusters))

	// Snapshot custom instructions + hash once per run; same reasoning as Stage 4.
	customInstructions := a.vlmManager.CustomInstructions()
	customHash := vlm.HashCustomInstructions(customInstructions)

	photosOf, err := a.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		logger.Log.Warn("app: VLM Stage 5 — failed to load the photos of people", "error", err)
	}

	// Pre-load existing rankings into a label->row map so the per-cluster cache
	// check is a hash lookup, not an extra query each iteration.
	cachedRankings := make(map[string]storage.VLMRankingGroupRow)
	if existing, errLoad := a.store.GetVLMRankingsForFolder(folderPath); errLoad == nil {
		for _, g := range existing {
			cachedRankings[g.GroupLabel] = g
		}
	}

	var stage5Tokens, stage5Groups, stage5CacheHits int
	engineOK := true
	var engineErr error

	for i, cluster := range clusters {
		if ctx.Err() != nil {
			return
		}
		if cluster.PhotoCount < 2 || cluster.PhotoCount > 5 {
			continue // Only rank groups of 2-5 photos.
		}

		// Cache hit: the same photos were already ranked under the current prompt
		// version and custom-instructions hash — skip the LLM call.
		// A ranking without photos is a failed try, which another model may do better.
		cached, ok := cachedRankings[cluster.Label]
		matches := ok && rankingMatches(&cached, &cluster, photosOf[cluster.ID])
		usable := matches && len(cached.Rankings) > 0
		if matches &&
			cached.PromptVersion == vlm.PromptVersion &&
			cached.CustomInstructionsHash == customHash &&
			(usable || cached.ModelName == a.vlmManager.ProviderModelInfo().Name) {
			stage5CacheHits++
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "rank", Current: i + 1, Total: len(clusters),
			})
			continue
		}

		detections, _ := a.store.GetFaceDetectionsForCluster(cluster.ID)
		if len(detections) < 2 {
			continue
		}

		// Collect unique photo paths from detections (a photo can have multiple faces).
		seen := make(map[string]bool)
		imagePaths := make([]string, 0, 5)
		photoByImage := make(map[string]string, 5)
		photoScores := make([]vlm.PhotoContext, 0, 5)
		for _, d := range detections {
			if seen[d.PhotoPath] || len(imagePaths) >= 5 {
				continue
			}
			seen[d.PhotoPath] = true
			imagePath, err := a.vlmImagePath(d.PhotoPath)
			if err != nil {
				logger.Log.Warn("app: no image to rank", "path", d.PhotoPath, "error", err)
				continue
			}
			vlmScore, _ := a.store.GetVLMScore(d.PhotoPath)
			pc := vlm.PhotoContext{}
			if vlmScore != nil {
				pc.Aesthetic = vlmScore.Aesthetic
				pc.Sharpness = vlmScore.TechnicalQual
			}
			imagePaths = append(imagePaths, imagePath)
			photoByImage[imagePath] = d.PhotoPath
			photoScores = append(photoScores, pc)
		}

		if len(imagePaths) < 2 {
			continue
		}

		req := vlm.RankRequest{
			PhotoPaths:         imagePaths,
			TokenBudget:        vlmRankTokens,
			PhotoScores:        photoScores,
			CustomInstructions: customInstructions,
		}

		result, err := inferForAnalysis(a.vlmManager, engineUsed, func() (*vlm.RankingResult, error) {
			return a.vlmManager.RankPhotos(ctx, req)
		})
		if err != nil {
			if ctx.Err() != nil {
				return // The cancel stopped it, not the photos.
			}
			if engineGone(err) {
				a.noteVLMSetupIssue(err)
				logger.Log.Warn("app: VLM engine unavailable or stopped, skipping remaining groups",
					"remaining", len(clusters)-i, "error", err)
				engineOK = false
				engineErr = err
				break
			}
			logger.Log.Warn("app: VLM ranking failed", "cluster", cluster.Label, "error", err)
			result = &vlm.RankingResult{}
		}
		if len(result.Ranked) == 0 && usable {
			// Made with other instructions, but better than none. The next analysis
			// tries again.
			logger.Log.Info("app: keeping the earlier ranking", "cluster", cluster.Label)
			a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
				Step: "rank", Current: i + 1, Total: len(clusters),
			})
			continue
		}
		// Without an earlier ranking, a failure is saved as one without photos, or
		// every analysis would try this person again.

		stage5Tokens += result.TokensUsed
		stage5Groups++

		// Save ranking.
		modelInfo := a.vlmManager.ProviderModelInfo()
		rankings := make([]storage.VLMRankingRow, len(result.Ranked))
		for j, r := range result.Ranked {
			rankings[j] = storage.VLMRankingRow{
				PhotoPath:     photoByImage[r.PhotoPath],
				Rank:          r.Rank,
				RelativeScore: r.Score,
				Notes:         r.Notes,
			}
		}
		_ = a.store.SaveVLMRanking(storage.VLMRankingGroupRow{ //nolint:errcheck // best-effort persistence
			FolderPath:             folderPath,
			GroupLabel:             cluster.Label,
			PhotoCount:             cluster.PhotoCount, // tells later whether photos were added
			Explanation:            result.Explanation,
			ModelName:              modelInfo.Name,
			PromptVersion:          vlm.PromptVersion,
			CustomInstructionsHash: customHash,
			Rankings:               rankings,
		})

		a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
			Step: "rank", Current: i + 1, Total: len(clusters),
		})
	}

	if engineOK {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "rank", Total: len(clusters)})
	} else {
		a.emitVLMStepFailed(ctx, "rank", engineErr)
	}
	logger.Log.Info("app: VLM Stage 5 complete",
		"groups", stage5Groups,
		"cacheHits", stage5CacheHits,
		"tokens", stage5Tokens,
	)

	// Record token usage.
	if stage5Groups > 0 {
		modelInfo := a.vlmManager.ProviderModelInfo()
		_ = a.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage5",
			TokensOutput: stage5Tokens,
			PhotoCount:   stage5Groups,
		})
	}
}
