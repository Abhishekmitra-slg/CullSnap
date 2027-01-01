package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"errors"
	"sync"
)

// rankOutcome is what the ranking step did.
type rankOutcome struct {
	groups, tokens, cacheHits int
	failed                    int   // people who could not be ranked
	stop                      error // why the run stopped early, or nil
	unsaved                   int   // rankings that could not be stored
	photos                    int   // in the rankings that were stored
}

// rankPeople compares the photos of each person of a folder.
func (a *App) rankPeople(ctx context.Context, folderPath string, clusters []storage.FaceCluster, d *describing) rankOutcome {
	var (
		mu       sync.Mutex
		out      rankOutcome
		next     int
		finished int
	)
	customHash := vlm.HashCustomInstructions(d.instructions)
	modelName := d.by.ProviderModelInfo().Name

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

	progress := func(i int) {
		mu.Lock()
		defer mu.Unlock()
		// One worker counts in the order of the people, several by what is done.
		current := i + 1
		if d.workers > 1 {
			finished++
			current = finished
		}
		a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{Step: "rank", Current: current, Total: len(clusters)})
	}
	take := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil || out.stop != nil || next >= len(clusters) {
			return 0, false
		}
		next++
		return next - 1, true
	}

	if len(clusters) == 0 {
		return out
	}
	by, err := a.startRun(trace.RunRank, d.source, folderPath, d.ledgerRun, d.partOf)
	if err != nil {
		logger.Log.Error("app: comparisons are not recorded, so none are made", "folder", folderPath, "error", err)
		out.stop = err
		return out
	}
	defer func() { a.endRun(ctx, by, stepOutcome(out.stop, out.failed+out.unsaved), out.photos) }()

	one := func(i int) {
		cluster := clusters[i]
		group, ok := d.group(cluster, photosOf[cluster.ID])
		if !ok || d.skipRank != nil && d.skipRank(cluster.Label) {
			return
		}

		// Cache hit: the same photos were already ranked under the current prompt
		// version and custom-instructions hash — skip the LLM call.
		// A ranking without photos is a failed try, which another model may do better.
		cached, found := cachedRankings[cluster.Label]
		matches := found && analysis.RankingMatches(&cached, &cluster, photosOf[cluster.ID])
		usable := matches && len(cached.Rankings) > 0
		if d.cached && matches &&
			cached.PromptVersion == describe.PromptVersion &&
			cached.CustomInstructionsHash == customHash &&
			(usable || cached.ModelName == modelName) {
			mu.Lock()
			out.cacheHits++
			mu.Unlock()
			progress(i)
			return
		}

		imagePaths, photoByImage, photoScores := a.rankInput(cluster, group, d)
		if len(imagePaths) < 2 {
			return
		}

		result, err := d.inferRank(ctx, describe.RankRequest{
			PhotoPaths:         imagePaths,
			TokenBudget:        vlmRankTokens,
			PhotoScores:        photoScores,
			CustomInstructions: d.instructions,
		})
		if err != nil {
			if ctx.Err() != nil {
				return // The cancel stopped it, not the photos.
			}
			kind := d.classify(err)
			if kind == failStop {
				mu.Lock()
				first := out.stop == nil
				if first {
					out.stop = err
				}
				mu.Unlock()
				if first {
					logger.Log.Warn("app: ranking stopped, skipping the remaining people", "error", err)
				}
				return
			}
			logger.Log.Warn("app: VLM ranking failed", "cluster", cluster.Label, "error", err)
			mu.Lock()
			out.failed++
			mu.Unlock()
			if kind != failPhoto {
				progress(i) // says nothing about the photos, so nothing is saved
				return
			}
			result = &describe.RankingResult{}
		}
		if len(result.Ranked) == 0 && usable {
			// Made with other instructions, but better than none. The next analysis
			// tries again.
			logger.Log.Info("app: keeping the earlier ranking", "cluster", cluster.Label)
			// One that was asked to be made again now counts as made, or every
			// later run would pay for this person again.
			if cached.PromptVersion == storage.PromptToReplace {
				if err := a.store.KeepVLMRanking(folderPath, cluster.Label, describe.PromptVersion, customHash); err != nil {
					logger.Log.Warn("app: failed to keep ranking", "cluster", cluster.Label, "error", err)
					mu.Lock()
					out.unsaved++
					mu.Unlock()
				} else if d.ranked != nil {
					d.ranked(cluster.Label)
				}
			}
			progress(i)
			return
		}
		// Without an earlier ranking, a failure is saved as one without photos, or
		// every analysis would try this person again.

		mu.Lock()
		out.tokens += result.TokensUsed
		out.groups++
		mu.Unlock()

		// Save ranking.
		rankings := make([]storage.VLMRankingRow, len(result.Ranked))
		for j, r := range result.Ranked {
			rankings[j] = storage.VLMRankingRow{
				PhotoPath:     photoByImage[r.PhotoPath],
				Rank:          r.Rank,
				RelativeScore: r.Score,
				Notes:         r.Notes,
			}
		}
		saveErr := a.store.SaveVLMRanking(by, storage.VLMRankingGroupRow{
			FolderPath:             folderPath,
			GroupLabel:             cluster.Label,
			PhotoCount:             cluster.PhotoCount, // tells later whether photos were added
			Explanation:            result.Explanation,
			ModelName:              modelName,
			PromptVersion:          describe.PromptVersion,
			CustomInstructionsHash: customHash,
			Rankings:               rankings,
		})
		if saveErr != nil {
			logger.Log.Warn("app: failed to save ranking", "cluster", cluster.Label, "error", saveErr)
			mu.Lock()
			out.unsaved++
			mu.Unlock()
		} else {
			mu.Lock()
			out.photos += len(rankings)
			mu.Unlock()
			if d.ranked != nil {
				d.ranked(cluster.Label)
			}
		}
		progress(i)
	}

	runWorkers(d.workers, "ranking", func() {
		for i, ok := take(); ok; i, ok = take() {
			one(i)
		}
	})
	return out
}

// rankInput collects the pictures of one person and their earlier scores.
func (a *App) rankInput(cluster storage.FaceCluster, group []string, d *describing) (imagePaths []string, photoByImage map[string]string, photoScores []describe.PhotoContext) {
	detections, _ := a.store.GetFaceDetectionsForCluster(cluster.ID)
	if len(detections) < 2 {
		return nil, nil, nil
	}
	wanted := make(map[string]bool, len(group))
	for _, path := range group {
		wanted[path] = true
	}

	// Collect unique photo paths from detections (a photo can have multiple faces).
	seen := make(map[string]bool)
	photoByImage = make(map[string]string, d.maxGroup)
	for _, det := range detections {
		if seen[det.PhotoPath] || group != nil && !wanted[det.PhotoPath] || len(imagePaths) >= d.maxGroup {
			continue
		}
		seen[det.PhotoPath] = true
		imagePath, err := d.picture(det.PhotoPath)
		if err != nil {
			logger.Log.Warn("app: no image to rank", "path", det.PhotoPath, "error", err)
			continue
		}
		vlmScore, _ := a.store.GetVLMScore(det.PhotoPath)
		pc := describe.PhotoContext{}
		if vlmScore != nil {
			pc.Aesthetic = vlmScore.Aesthetic
			pc.Sharpness = vlmScore.TechnicalQual
		}
		imagePaths = append(imagePaths, imagePath)
		photoByImage[imagePath] = det.PhotoPath
		photoScores = append(photoScores, pc)
	}
	return imagePaths, photoByImage, photoScores
}

// runVLMStage5 ranks photos within face clusters using the VLM.
func (a *App) runVLMStage5(ctx context.Context, folderPath string, engineUsed *bool, partOf trace.By) {
	clusters, err := a.store.GetFaceClusters(folderPath)
	if err != nil || len(clusters) == 0 {
		logger.Log.Debug("app: VLM Stage 5 skipped — no clusters")
		return
	}

	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "rank", Total: len(clusters)})
	logger.Log.Info("app: VLM Stage 5 starting", "groups", len(clusters))

	d := a.localDescribing(nil, engineUsed)
	d.partOf = partOf
	out := a.rankPeople(ctx, folderPath, clusters, d)
	// Before a stopped run is left: what it compared was used all the same.
	if out.groups > 0 {
		modelInfo := d.by.ProviderModelInfo()
		_ = a.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage5",
			TokensOutput: out.tokens,
			PhotoCount:   out.groups,
		})
		a.usageChanged()
	}
	if ctx.Err() != nil {
		return
	}

	if !errors.Is(out.stop, vlm.ErrEngineUnavailable) && !errors.Is(out.stop, vlm.ErrEngineStopped) {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "rank", Total: len(clusters)})
	} else {
		a.emitVLMStepFailed(ctx, "rank", out.stop)
	}
	logger.Log.Info("app: VLM Stage 5 complete",
		"groups", out.groups,
		"cacheHits", out.cacheHits,
		"tokens", out.tokens,
	)
}
