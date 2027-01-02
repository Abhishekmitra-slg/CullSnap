package analysis

import (
	"context"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"errors"
	"sync"
)

// RankOutcome is what the ranking step did.
type RankOutcome struct {
	Groups, Tokens, CacheHits int
	Failed                    int   // people who could not be ranked
	Stop                      error // why the run stopped early, or nil
	Unsaved                   int   // rankings that could not be stored
	Photos                    int   // in the rankings that were stored
	People                    int   // whose photos were put in order
}

// Rank compares the photos of each person of a folder.
func (w *Descriptions) Rank(ctx context.Context, folderPath string, clusters []storage.FaceCluster, d *Describing) RankOutcome {
	var (
		mu       sync.Mutex
		out      RankOutcome
		next     int
		finished int
	)
	customHash := vlm.HashCustomInstructions(d.Instructions)
	modelName := d.By.ProviderModelInfo().Name

	photosOf, err := w.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: VLM Stage 5 — failed to load the photos of people", "error", err)
	}

	// Pre-load existing rankings into a label->row map so the per-cluster cache
	// check is a hash lookup, not an extra query each iteration.
	cachedRankings := make(map[string]storage.VLMRankingGroupRow)
	if existing, errLoad := w.store.GetVLMRankingsForFolder(folderPath); errLoad == nil {
		for _, g := range existing {
			cachedRankings[g.GroupLabel] = g
		}
	}

	progress := func(i int) {
		mu.Lock()
		defer mu.Unlock()
		// One worker counts in the order of the people, several by what is done.
		current := i + 1
		if d.Workers > 1 {
			finished++
			current = finished
		}
		w.progress.Step(ctx, "ai:step-progress", AIStepEvent{Step: "rank", Current: current, Total: len(clusters)})
	}
	take := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil || out.Stop != nil || next >= len(clusters) {
			return 0, false
		}
		next++
		return next - 1, true
	}

	if len(clusters) == 0 {
		return out
	}
	by, err := StartRun(w.store, trace.RunRank, d.Source, folderPath, d.LedgerRun, d.PartOf)
	if err != nil {
		logger.Log.Error("analysis: comparisons are not recorded, so none are made", "folder", folderPath, "error", err)
		out.Stop = err
		return out
	}
	defer func() { EndRun(ctx, w.store, by, stepOutcome(out.Stop, out.Failed+out.Unsaved), out.Photos) }()

	one := func(i int) {
		cluster := clusters[i]
		group, ok := d.Group(cluster, photosOf[cluster.ID])
		if !ok || d.SkipRank != nil && d.SkipRank(cluster.Label) {
			return
		}

		// Cache hit: the same photos were already ranked under the current prompt
		// version and custom-instructions hash — skip the LLM call.
		// A ranking without photos is a failed try, which another model may do better.
		cached, found := cachedRankings[cluster.Label]
		matches := found && RankingMatches(&cached, &cluster, photosOf[cluster.ID])
		usable := matches && len(cached.Rankings) > 0
		if d.Cached && matches &&
			cached.PromptVersion == describe.PromptVersion &&
			cached.CustomInstructionsHash == customHash &&
			(usable || cached.ModelName == modelName) {
			mu.Lock()
			out.CacheHits++
			mu.Unlock()
			progress(i)
			return
		}

		imagePaths, photoByImage, photoScores := w.rankInput(cluster, group, d)
		if len(imagePaths) < 2 {
			return
		}

		result, err := d.InferRank(ctx, describe.RankRequest{
			PhotoPaths:         imagePaths,
			TokenBudget:        vlmRankTokens,
			PhotoScores:        photoScores,
			CustomInstructions: d.Instructions,
		})
		if err != nil {
			if ctx.Err() != nil {
				return // The cancel stopped it, not the photos.
			}
			kind := d.Classify(err)
			if kind == FailStop {
				mu.Lock()
				first := out.Stop == nil
				if first {
					out.Stop = err
				}
				mu.Unlock()
				if first {
					logger.Log.Warn("analysis: ranking stopped, skipping the remaining people", "error", err)
				}
				return
			}
			logger.Log.Warn("analysis: VLM ranking failed", "cluster", cluster.Label, "error", err)
			mu.Lock()
			out.Failed++
			mu.Unlock()
			if kind != FailPhoto {
				progress(i) // says nothing about the photos, so nothing is saved
				return
			}
			result = &describe.RankingResult{}
		}
		if len(result.Ranked) == 0 && usable {
			// Made with other instructions, but better than none. The next analysis
			// tries again.
			logger.Log.Info("analysis: keeping the earlier ranking", "cluster", cluster.Label)
			// One that was asked to be made again now counts as made, or every
			// later run would pay for this person again.
			if cached.PromptVersion == storage.PromptToReplace {
				if err := w.store.KeepVLMRanking(folderPath, cluster.Label, describe.PromptVersion, customHash); err != nil {
					logger.Log.Warn("analysis: failed to keep ranking", "cluster", cluster.Label, "error", err)
					mu.Lock()
					out.Unsaved++
					mu.Unlock()
				} else if d.Ranked != nil {
					d.Ranked(cluster.Label)
				}
			}
			progress(i)
			return
		}
		// Without an earlier ranking, a failure is saved as one without photos, or
		// every analysis would try this person again.

		mu.Lock()
		out.Tokens += result.TokensUsed
		out.Groups++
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
		saveErr := w.store.SaveVLMRanking(by, storage.VLMRankingGroupRow{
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
			logger.Log.Warn("analysis: failed to save ranking", "cluster", cluster.Label, "error", saveErr)
			mu.Lock()
			out.Unsaved++
			mu.Unlock()
		} else {
			mu.Lock()
			out.Photos += len(rankings)
			if len(rankings) > 0 {
				out.People++
			}
			mu.Unlock()
			if d.Ranked != nil {
				d.Ranked(cluster.Label)
			}
		}
		progress(i)
	}

	runWorkers(d.Workers, "ranking", func() {
		for i, ok := take(); ok; i, ok = take() {
			one(i)
		}
	})
	return out
}

// rankInput collects the pictures of one person and their earlier scores.
func (w *Descriptions) rankInput(cluster storage.FaceCluster, group []string, d *Describing) (imagePaths []string, photoByImage map[string]string, photoScores []describe.PhotoContext) {
	detections, _ := w.store.GetFaceDetectionsForCluster(cluster.ID)
	if len(detections) < 2 {
		return nil, nil, nil
	}
	wanted := make(map[string]bool, len(group))
	for _, path := range group {
		wanted[path] = true
	}

	// Collect unique photo paths from detections (a photo can have multiple faces).
	seen := make(map[string]bool)
	photoByImage = make(map[string]string, d.MaxGroup)
	for _, det := range detections {
		if seen[det.PhotoPath] || group != nil && !wanted[det.PhotoPath] || len(imagePaths) >= d.MaxGroup {
			continue
		}
		seen[det.PhotoPath] = true
		imagePath, err := d.Picture(det.PhotoPath)
		if err != nil {
			logger.Log.Warn("analysis: no image to rank", "path", det.PhotoPath, "error", err)
			continue
		}
		vlmScore, _ := w.store.GetVLMScore(det.PhotoPath)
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

// RankHere ranks photos within face clusters using the VLM. It returns for how
// many people it did.
func (w *Descriptions) RankHere(ctx context.Context, folderPath string, engineUsed *bool, partOf trace.By) int {
	clusters, err := w.store.GetFaceClusters(folderPath)
	if err != nil || len(clusters) == 0 {
		logger.Log.Debug("analysis: VLM Stage 5 skipped — no clusters")
		return 0
	}

	w.progress.Step(ctx, "ai:step-started", AIStepEvent{Step: "rank", Total: len(clusters)})
	logger.Log.Info("analysis: VLM Stage 5 starting", "groups", len(clusters))

	d := w.local(nil, engineUsed)
	d.PartOf = partOf
	out := w.Rank(ctx, folderPath, clusters, d)
	// Before a stopped run is left: what it compared was used all the same.
	if out.Groups > 0 {
		modelInfo := d.By.ProviderModelInfo()
		_ = w.store.RecordTokenUsage(storage.TokenUsageRow{
			Provider:     modelInfo.Backend + "/" + modelInfo.Name,
			FolderPath:   folderPath,
			Stage:        "stage5",
			TokensOutput: out.Tokens,
			PhotoCount:   out.Groups,
		})
		w.usageChanged()
	}
	if ctx.Err() != nil {
		return out.People
	}

	if !errors.Is(out.Stop, vlm.ErrEngineUnavailable) && !errors.Is(out.Stop, vlm.ErrEngineStopped) {
		w.progress.Step(ctx, "ai:step-completed", AIStepEvent{Step: "rank", Total: len(clusters)})
	} else {
		w.stepStopped(ctx, "rank", out.Stop)
	}
	logger.Log.Info("analysis: VLM Stage 5 complete",
		"groups", out.Groups,
		"cacheHits", out.CacheHits,
		"tokens", out.Tokens,
	)
	return out.People
}
