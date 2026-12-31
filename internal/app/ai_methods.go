package app

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// GetAIScoringStatus returns the current AI scoring configuration and plugin status.
func (a *App) GetAIScoringStatus() (*AIScoringStatus, error) {
	logger.Log.Debug("app: getting AI scoring status")
	if err := a.waitReady(); err != nil {
		return nil, err
	}
	enabled := a.config().AIScoringEnabled
	if a.registry == nil {
		return &AIScoringStatus{Enabled: enabled}, nil
	}

	statuses := a.registry.PluginStatuses()
	status := &AIScoringStatus{
		Enabled:   enabled,
		Plugins:   statuses,
		Ready:     a.registry.Available(),
		HasModels: a.hasModelFiles(),
	}
	return status, nil
}

// hasModelFiles reports whether the files of all AI models are on disk, which does
// not mean that they can be loaded.
func (a *App) hasModelFiles() bool {
	return a.onDisk(a.registry.DownloadableModels())
}

// recognitionDamaged reports whether the face recognition model was downloaded but
// is not in use. Photos are still scored then, so nothing else would tell the user.
func (a *App) recognitionDamaged() bool {
	for _, plugin := range a.registry.GetByCategory(scoring.CategoryRecognition) {
		if !plugin.Available() && a.onDisk(plugin.Models()) {
			return true
		}
	}
	return false
}

// onDisk reports whether the files of all given models exist.
func (a *App) onDisk(models []scoring.ModelSpec) bool {
	layout, err := a.layout()
	if err != nil {
		logger.Log.Warn("app: failed to find the model folder for model check", "error", err)
		return false
	}
	for _, m := range models {
		if _, err := os.Stat(filepath.Join(layout.Runtime, "models", m.Filename)); err != nil {
			return false
		}
	}
	return true
}

// SetAIScoringEnabled enables or disables AI scoring and persists the setting.
func (a *App) SetAIScoringEnabled(enabled bool) error {
	logger.Log.Info("app: setting AI scoring enabled", "enabled", enabled)
	if err := a.waitReady(); err != nil {
		return err
	}
	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()
	if err := a.store.SetConfig("ai_scoring_enabled", strconv.FormatBool(enabled)); err != nil {
		return fmt.Errorf("failed to save the AI scoring setting: %w", err)
	}
	cfg := *a.config()
	cfg.AIScoringEnabled = enabled
	a.settings.current.Store(&cfg)
	return nil
}

// GetAIResults returns all AI scores and face clusters for a folder.
func (a *App) GetAIResults(folderPath string) (*AIResults, error) {
	logger.Log.Debug("app: getting AI results", "folder", folderPath)

	scores, err := a.aiScoresForFolder(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get AI scores: %w", err)
	}

	people, err := a.store.GetAllFaceClusters(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get face clusters: %w", err)
	}

	photos, err := a.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get photos of face clusters: %w", err)
	}
	var clusters, hidden []storage.FaceCluster
	for i := range people {
		person := people[i]
		person.PhotoPaths = photos[person.ID]
		person.PhotoCount = len(person.PhotoPaths)
		if person.Hidden {
			hidden = append(hidden, person)
		} else {
			clusters = append(clusters, person)
		}
	}

	logger.Log.Debug("app: AI results loaded",
		"folder", folderPath,
		"scoreCount", len(scores),
		"clusterCount", len(clusters),
		"hiddenCount", len(hidden),
	)

	return &AIResults{Scores: scores, Clusters: clusters, HiddenClusters: hidden, Undescribed: a.undescribedPhotos(folderPath)}, nil
}

// undescribedPhotos returns the scored photos of a folder that have no description
// but would get one. It is empty where photos can't be described.
func (a *App) undescribedPhotos(folderPath string) []string {
	if a.waitReady() != nil || !a.canDescribe() {
		return nil
	}
	scores, described, err := a.loadDescriptionState(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to look up missing descriptions", "folder", folderPath, "error", err)
		return nil
	}
	var paths []string
	for path := range scores {
		if !described[path] && scores[path].DescribeFailures < maxDescribeAttempts {
			paths = append(paths, path)
		}
	}
	if !vlm.BuildExecutionPlan(len(paths), a.vlmHWProfile.Tier).VLMEnabled {
		return nil
	}
	sort.Strings(paths)
	return paths
}

// GetPhotoAIScore returns the AI score and face detections for a single photo.
func (a *App) GetPhotoAIScore(photoPath string) (*PhotoAIScore, error) {
	logger.Log.Debug("app: getting photo AI score", "path", photoPath)

	score, err := a.aiScore(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get AI score: %w", err)
	}

	detections, err := a.store.GetFaceDetections(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get face detections: %w", err)
	}

	// Face boxes found before the photo was turned upright would sit in the wrong
	// places. Analysing the folder again finds them anew.
	if existing, err := a.store.GetAIScore(photoPath); err == nil && existing != nil && analyzedSideways(photoPath, existing.Provider) {
		logger.Log.Debug("app: hiding face boxes from a sideways analysis", "path", photoPath)
		detections = nil
	}

	return &PhotoAIScore{Score: score, Detections: detections}, nil
}

// uprightMark ends the provider of a score made from a turned RAW photo that was
// read upright.
const uprightMark = "+upright"

// analyzedSideways reports whether a score was made before the photo's
// orientation was applied.
func analyzedSideways(photoPath, provider string) bool {
	return !strings.HasSuffix(provider, uprightMark) && raw.IsTurned(photoPath)
}

// RenameFaceCluster updates the label for a face cluster.
func (a *App) RenameFaceCluster(clusterID int, label string) error {
	logger.Log.Info("app: renaming face cluster", "clusterID", clusterID, "label", label)
	return a.store.RenameFaceCluster(int64(clusterID), label)
}

// MergeFaceClusters merges sourceID into targetID.
func (a *App) MergeFaceClusters(sourceID, targetID int) error {
	logger.Log.Info("app: merging face clusters", "source", sourceID, "target", targetID)
	return a.store.MergeFaceClusters(int64(sourceID), int64(targetID))
}

// HideFaceCluster sets the hidden flag on a cluster.
func (a *App) HideFaceCluster(clusterID int, hidden bool) error {
	logger.Log.Info("app: hiding face cluster", "clusterID", clusterID, "hidden", hidden)
	return a.store.HideFaceCluster(int64(clusterID), hidden)
}

// analysisPreflight returns why AI analysis cannot start, or nil if it can. The
// message is shown to the user as is, so platform support is checked before
// plugin readiness: suggesting a model download on Windows would be a dead end.
func analysisPreflight(enabled, platformSupported, pluginsReady, hasModelFiles bool) error {
	switch {
	case !enabled:
		return errors.New("AI scoring is disabled. Enable it in Settings")
	case !platformSupported:
		return errors.New("AI analysis is not supported on Windows yet. The rest of CullSnap works without it")
	case !pluginsReady && hasModelFiles:
		return errors.New("AI models could not be loaded. Download them again in Settings under AI Scoring, which replaces damaged files")
	case !pluginsReady:
		return errors.New("AI models are not installed. Download them in Settings under AI Scoring")
	default:
		return nil
	}
}

// RunAIAnalysis starts AI scoring and clustering for all photos in a folder.
func (a *App) RunAIAnalysis(folderPath string) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	pluginsReady := a.registry != nil && a.registry.Available()
	if err := analysisPreflight(a.config().AIScoringEnabled, scoring.LocalInferenceSupported, pluginsReady, a.registry != nil && a.hasModelFiles()); err != nil {
		logger.Log.Warn("app: AI analysis not started", "folder", folderPath, "error", err)
		return err
	}

	if err := a.countAnalysis(); err != nil {
		return err
	}

	a.analysisMu.Lock()
	if a.analysisCancel != nil {
		a.analysisCancel()
	}
	ctx, cancel := context.WithCancel(a.appContext())
	a.analysisCancel = cancel
	a.analysisMu.Unlock()

	logger.Log.Info("app: starting AI analysis", "folder", folderPath)
	job := a.jobs.Start(jobAnalysis, folderPath, unitPhotos, cancel)
	job.AllowPause() // scores and descriptions are kept, and a new run skips them
	ctx = context.WithValue(ctx, analysisJobKey{}, job)

	started := a.runInBackground("AI analysis", func(context.Context) {
		defer a.analysesRunning.Add(-1)
		defer cancel()
		defer job.Finish(ctx, nil)
		a.runAIAnalysisPipeline(ctx, folderPath)
	}, func(error) {
		// The progress window only closes on an event.
		a.emit("ai:error", map[string]interface{}{
			"step":  "scoring",
			"error": "The analysis stopped because of an unexpected error. Details are in the log",
		})
	})
	if !started {
		job.End(context.Canceled)
		a.analysesRunning.Add(-1)
		cancel()
		return errShuttingDown
	}
	return nil
}

// countAnalysis adds a running analysis, unless imported photos are being moved. It
// counts before it checks, see MoveImports.
func (a *App) countAnalysis() error {
	a.analysesRunning.Add(1)
	if a.importsMove.copying.Load() {
		a.analysesRunning.Add(-1)
		logger.Log.Info("app: AI analysis not started, imported photos are being moved")
		return errMovingImports
	}
	return nil
}

// CancelAIAnalysis cancels any in-progress AI analysis.
func (a *App) CancelAIAnalysis() error {
	a.analysisMu.Lock()
	defer a.analysisMu.Unlock()
	if a.analysisCancel != nil {
		logger.Log.Info("app: cancelling AI analysis")
		a.analysisCancel()
		a.analysisCancel = nil
	}
	return nil
}

// ClearAIData makes the next RunAIAnalysis process every photo of a folder again.
// Names, merges and hidden people carry over to it, unless forgetPeople is set,
// which is the only way to undo a merge.
func (a *App) ClearAIData(folderPath string, forgetPeople bool) (err error) {
	_, end, err := a.begin("AI data removal")
	if err != nil {
		return err
	}
	defer end(&err)

	logger.Log.Info("app: clearing AI data", "folder", folderPath, "forgetPeople", forgetPeople)
	// Before anything is deleted: a drive that is not connected has not lost its
	// photos, and they could not be analysed again. Its folder can still be there, empty.
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		logger.Log.Error("app: AI data not cleared, folder cannot be read", "folder", folderPath, "error", err)
		return fmt.Errorf("open folder: %w", err)
	}
	if len(entries) == 0 {
		logger.Log.Error("app: AI data not cleared, folder is empty", "folder", folderPath)
		return errors.New("the folder is empty. If it is on a drive, check that the drive is connected")
	}
	if forgetPeople {
		if err := a.store.DeleteAIDataForFolder(folderPath); err != nil {
			logger.Log.Error("app: failed to clear AI data", "error", err)
			return fmt.Errorf("clear AI data: %w", err)
		}
		return a.clearFacePictures()
	}

	// The scores stay until they are replaced, because a photo that cannot be
	// analysed this time, or is not reached before a cancel, would lose its people.
	if err := a.store.MarkAIDataOutdated(folderPath); err != nil {
		logger.Log.Error("app: failed to mark AI data as outdated", "error", err)
		return fmt.Errorf("clear AI data: %w", err)
	}
	if err := a.forgetMissingPhotos(folderPath); err != nil {
		return err
	}
	return a.clearFacePictures()
}

// clearFacePictures removes the cached pictures of faces, which would otherwise stay
// after what they were made from is gone.
func (a *App) clearFacePictures() error {
	if a.thumbCache == nil {
		return nil
	}
	if err := cullImage.ClearFacePictures(a.thumbCache.CacheDir()); err != nil {
		logger.Log.Error("app: pictures of faces not removed", "error", err)
		return fmt.Errorf("clear AI data: %w", err)
	}
	return nil
}

// forgetMissingPhotos removes the AI data of photos that are no longer in a folder,
// which no analysis would replace.
func (a *App) forgetMissingPhotos(folderPath string) error {
	scores, err := a.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return fmt.Errorf("load scores: %w", err)
	}
	for i := range scores {
		if _, err := os.Stat(scores[i].PhotoPath); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		logger.Log.Debug("app: forgetting missing photo", "path", scores[i].PhotoPath)
		if err := a.store.DeleteAIDataForPhoto(scores[i].PhotoPath); err != nil {
			return fmt.Errorf("forget missing photo: %w", err)
		}
	}
	return nil
}

// DownloadAIModels provisions ONNX Runtime and downloads all model files,
// then initialises the plugins.
func (a *App) DownloadAIModels() (err error) {
	ctx, end, err := a.begin("AI model download")
	if err != nil {
		return err
	}
	defer end(&err)
	logger.Log.Info("app: downloading AI models and runtime")
	if a.registry == nil {
		return fmt.Errorf("plugin registry not initialized")
	}
	job := a.jobs.Start(jobAIModels, "", unitBytes, nil)
	defer job.Finish(ctx, &err)

	layout, err := a.layout()
	if err != nil {
		return err
	}
	cullsnapDir := layout.Runtime

	// Step 1: Provision ONNX Runtime shared library.
	libPath, err := scoring.ProvisionONNXRuntime(ctx, cullsnapDir)
	if err != nil {
		return fmt.Errorf("provision ONNX Runtime: %w", err)
	}
	logger.Log.Info("app: ONNX Runtime provisioned", "path", libPath)

	// Step 2: Download all model files via a shared ModelManager.
	// This manager uses the same directory (~/.cullsnap/models/) that each plugin's
	// own ModelManager references, so InitAll below will find the files correctly.
	mm, mmErr := scoring.NewModelManager(cullsnapDir)
	if mmErr != nil {
		return fmt.Errorf("create model manager: %w", mmErr)
	}
	allModels := a.registry.DownloadableModels()
	mm.RegisterAll(allModels)
	if dlErr := mm.DownloadAll(ctx, func(name string, downloaded, total int64) {
		job.Progress(downloaded, total, name)
	}); dlErr != nil {
		return fmt.Errorf("download models: %w", dlErr)
	}

	// Verify every model file exists before proceeding to init.
	modelsDir := filepath.Join(cullsnapDir, "models")
	for _, m := range allModels {
		p := filepath.Join(modelsDir, m.Filename)
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("model file missing after download: %s: %w", m.Filename, err)
		}
	}
	logger.Log.Info("app: all models downloaded and verified", "count", len(allModels))

	// Step 3: Initialise all plugins with the provisioned runtime.
	if initErr := a.registry.InitAll(libPath); initErr != nil {
		return fmt.Errorf("init plugins: %w", initErr)
	}

	logger.Log.Info("app: AI models and runtime ready")
	return nil
}

// GetAIWeights returns the current score blending weights.
func (a *App) GetAIWeights() AIWeightsConfig {
	if a.waitReady() != nil || a.pipeline == nil {
		dw := scoring.DefaultWeights()
		return AIWeightsConfig{
			Aesthetic:   dw.Aesthetic,
			Sharpness:   dw.Sharpness,
			Face:        dw.Face,
			Composition: dw.Composition,
		}
	}
	w := a.pipeline.Weights()
	return AIWeightsConfig{
		Aesthetic:   w.Aesthetic,
		Sharpness:   w.Sharpness,
		Face:        w.Face,
		Composition: w.Composition,
	}
}

// SetAIWeights updates the score blending weights and persists them.
func (a *App) SetAIWeights(weights AIWeightsConfig) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	logger.Log.Info("app: setting AI weights",
		"aesthetic", weights.Aesthetic,
		"sharpness", weights.Sharpness,
		"face", weights.Face,
		"composition", weights.Composition,
	)
	sw := scoring.ScoreWeights{
		Aesthetic:   weights.Aesthetic,
		Sharpness:   weights.Sharpness,
		Face:        weights.Face,
		Composition: weights.Composition,
	}.Normalize()

	if a.pipeline != nil {
		a.pipeline.SetWeights(sw)
	}

	// Persist individual weights.
	for _, weight := range []struct {
		key   string
		value float64
	}{
		{"ai_weight_aesthetic", sw.Aesthetic},
		{"ai_weight_sharpness", sw.Sharpness},
		{"ai_weight_face", sw.Face},
		{"ai_weight_composition", sw.Composition},
	} {
		if err := a.store.SetConfig(weight.key, strconv.FormatFloat(weight.value, 'f', 4, 64)); err != nil {
			return fmt.Errorf("failed to save the score weights: %w", err)
		}
	}
	return nil
}

// loadAIWeights reads persisted weights from config KV and sets them on the pipeline.
func (a *App) loadAIWeights() {
	if a.pipeline == nil {
		return
	}
	w := scoring.DefaultWeights()
	if v, _ := a.store.GetConfig("ai_weight_aesthetic"); v != "" {
		w.Aesthetic, _ = strconv.ParseFloat(v, 64)
	}
	if v, _ := a.store.GetConfig("ai_weight_sharpness"); v != "" {
		w.Sharpness, _ = strconv.ParseFloat(v, 64)
	}
	if v, _ := a.store.GetConfig("ai_weight_face"); v != "" {
		w.Face, _ = strconv.ParseFloat(v, 64)
	}
	if compStr, _ := a.store.GetConfig("ai_weight_composition"); compStr != "" {
		if v, err := strconv.ParseFloat(compStr, 64); err == nil {
			w.Composition = v
		}
	}
	w = w.Normalize()
	a.pipeline.SetWeights(w)
	logger.Log.Debug("app: loaded AI weights",
		"aesthetic", w.Aesthetic,
		"sharpness", w.Sharpness,
		"face", w.Face,
		"composition", w.Composition,
	)
}

// ── Internal pipeline ───────────────────────────────────────────────────────

// runAIAnalysisPipeline scans photos, scores via worker pool, then clusters faces.
func (a *App) runAIAnalysisPipeline(ctx context.Context, folderPath string) {
	start := time.Now()

	// Step 1: Scan directory for photos.
	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "scanning", Total: 0})
	photos, err := scanner.ScanDirectory(folderPath)
	if err != nil {
		logger.Log.Error("app: AI analysis scan failed", "error", err)
		a.failAnalysis(ctx, "scanning", fmt.Sprintf("Scan failed: %v", err))
		return
	}
	total := len(photos)
	if total == 0 {
		logger.Log.Info("app: no photos found for AI analysis", "folder", folderPath)
		a.failAnalysis(ctx, "scanning", "No photos found in this folder")
		return
	}
	a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "scanning", Total: total})
	logger.Log.Info("app: AI analysis scanning complete", "photos", total)

	// Step 2: Filter already-scored photos.
	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "filtering", Total: total})
	var toScore []model.Photo
	for i := range photos {
		if ctx.Err() != nil {
			// The progress window only closes out on an event, so never return silently.
			logger.Log.Info("app: AI analysis cancelled during filtering")
			a.failAnalysis(ctx, "filtering", "Analysis cancelled")
			return
		}
		if a.needsAnalysis(photos[i].Path) {
			toScore = append(toScore, photos[i])
		}
	}
	a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "filtering", Total: len(toScore)})
	logger.Log.Info("app: AI analysis filtering complete", "toScore", len(toScore), "skipped", total-len(toScore))

	if ctx.Err() != nil {
		// Grouping replaces the stored groups, so it must not start while the app closes.
		a.failAnalysis(ctx, "filtering", "Analysis cancelled")
		return
	}

	var scored, faces int
	if len(toScore) > 0 {
		var ok bool
		if scored, faces, ok = a.scorePhotos(ctx, toScore, total-len(toScore)); !ok {
			return
		}
	}

	// Step 4: Cluster faces.
	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "clustering", Total: 0})
	clusterCount := a.runFaceClustering(folderPath)
	a.removeOutdatedRankings(folderPath)
	if a.recognitionDamaged() {
		logger.Log.Warn("app: people were not recognised, because the model could not be loaded")
		a.failAIStep(ctx, "clustering", "New faces could not be grouped by person, because the AI model could not be loaded. Download the models again in Settings under AI Scoring, which replaces damaged files")
	} else {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "clustering", Total: clusterCount})
	}

	// A model that was set up but no longer works must not look like a run
	// without descriptions; never having chosen one is fine.
	if issue := a.vlmSetupIssue(); issue != "" {
		a.failAIStep(ctx, "describe", issue)
	}

	worked := toScore
	described := 0
	var missing missingDescriptions
	if a.canDescribe() {
		// Not only the photos scored now: an earlier run may have been cancelled, or
		// its engine may have failed, before every photo was described.
		toDescribe := a.photosToDescribe(folderPath, photos, toScore)
		if len(toScore) == 0 {
			worked = toDescribe
		}
		plan := vlm.BuildExecutionPlan(len(toDescribe), a.vlmHWProfile.Tier)

		// Step 5: VLM Stage 4 — Individual photo scoring.
		engineOK := true
		engineUsed := false // by either step, see inferForAnalysis
		if plan.VLMEnabled && len(toDescribe) > 0 {
			described, engineOK = a.runVLMStage4(ctx, folderPath, toDescribe, plan, &engineUsed)
		}

		// Step 6: VLM Stage 5 — Pairwise ranking. People are ranked across the whole
		// folder, so its size decides. Skipped after an engine failure, since another
		// start would block again.
		folderPlan := vlm.BuildExecutionPlan(total, a.vlmHWProfile.Tier)
		if engineOK && ctx.Err() == nil && folderPlan.Stage5Count > 0 {
			a.runVLMStage5(ctx, folderPath, &engineUsed)
		}
		if plan.VLMEnabled {
			missing = a.countMissingDescriptions(folderPath, photos)
		}
	}

	// Only now, because descriptions change the scores.
	topPhoto, topScore := a.bestPhoto(worked)

	elapsed := time.Since(start).Milliseconds()
	cancelled := ctx.Err() != nil
	if !cancelled {
		analysisJob(ctx).Progress(int64(total), int64(total), "")
	}
	a.emit("ai:complete", AICompleteEvent{
		Scored:        scored,
		Faces:         faces,
		Clusters:      clusterCount,
		ElapsedMs:     elapsed,
		TopPhoto:      topPhoto,
		TopScore:      topScore,
		Cancelled:     cancelled,
		Described:     described,
		Undescribed:   missing.retry,
		Undescribable: missing.givenUp,
	})
	logger.Log.Info("app: AI analysis ended",
		"folder", folderPath,
		"cancelled", cancelled,
		"scored", scored,
		"faces", faces,
		"clusters", clusterCount,
		"described", described,
		"undescribed", missing.retry,
		"undescribable", missing.givenUp,
		"elapsedMs", elapsed,
	)
}

// scorePhotos runs the ONNX models on photos and returns how many worked and how
// many faces they have. skipped is the number of photos in the folder that already
// had a score. ok is false if the run ended here, which the frontend knows by then.
func (a *App) scorePhotos(ctx context.Context, toScore []model.Photo, skipped int) (photoCount, faceCount int, ok bool) {
	// Step 3: Score photos with worker pool.
	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "scoring", Current: skipped, Total: skipped + len(toScore)})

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
					saved = a.scoreAndSavePhoto(ctx, toScore[idx].Path, &scored, &totalFaces)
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
				a.emitAIStep(ctx, "ai:step-progress", AIStepEvent{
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
	a.pipeline.Unload()

	if ctx.Err() != nil {
		logger.Log.Info("app: AI analysis cancelled during scoring")
		a.failAnalysis(ctx, "scoring", "Analysis cancelled")
		return 0, 0, false
	}

	message, stop := scoringFailure(int(failed), int(scored), skipped)
	if stop {
		logger.Log.Error("app: no photo could be analysed", "photos", len(toScore))
		a.failAnalysis(ctx, "scoring", message)
		return 0, 0, false
	}
	if message != "" {
		logger.Log.Warn("app: some photos could not be analysed", "failed", failed, "total", len(toScore))
		a.failAIStep(ctx, "scoring", message)
	} else {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "scoring", Total: int(scored)})
	}
	logger.Log.Info("app: AI scoring phase complete", "scored", scored, "faces", totalFaces, "total", len(toScore))
	return int(scored), int(totalFaces), true
}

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

// needsAnalysis reports whether a photo has no score yet, was changed since, or was
// analysed before a model was added or replaced.
func (a *App) needsAnalysis(photoPath string) bool {
	existing, err := a.store.GetAIScore(photoPath)
	if err != nil {
		logger.Log.Warn("app: failed to load AI score", "path", photoPath, "error", err)
	}
	if existing == nil || existing.Provider == "" { // empty after MarkAIDataOutdated
		return true
	}
	if !a.pipeline.UpToDate(existing.Provider) {
		logger.Log.Debug("app: analysing again with new models", "path", photoPath, "before", existing.Provider)
		return true
	}
	if analyzedSideways(photoPath, existing.Provider) {
		logger.Log.Debug("app: analysing a turned photo again", "path", photoPath)
		return true
	}
	info, err := os.Stat(photoPath)
	return err != nil || fileChanged(existing, info)
}

// fileChanged reports whether a photo is not the file that was analysed. A date
// after the analysis is not enough to tell, because a different photo that was
// copied over this one can be older.
func fileChanged(score *storage.AIScore, info os.FileInfo) bool {
	if score.FileModified == 0 {
		return info.ModTime().After(score.ScoredAt)
	}
	return score.FileSize != info.Size() || score.FileModified != info.ModTime().UnixNano()
}

// scoreAndSavePhoto analyses a single photo and tells the frontend about it. It
// returns false if that failed.
func (a *App) scoreAndSavePhoto(
	ctx context.Context,
	photoPath string,
	scored, totalFaces *int64,
) bool {
	faceCount, err := a.analysePhoto(ctx, photoPath)
	if err != nil {
		logger.Log.Warn("app: failed to analyse photo", "path", photoPath, "error", err)
		return false
	}
	atomic.AddInt64(scored, 1)
	atomic.AddInt64(totalFaces, int64(faceCount))
	a.emitPhotoScored(photoPath)
	return true
}

// scoringFailure returns what to tell the user about photos that could not be
// analysed, or "" if there are none. stop is true if nothing in the folder has a
// result, so that the run does not end as if it had worked.
func scoringFailure(failed, scored, skipped int) (message string, stop bool) {
	if failed == 0 {
		return "", false
	}
	const rest = "could not be analyzed. The next analysis tries again. The log has the details"
	if scored == 0 && skipped == 0 {
		return "The photos " + rest, true
	}
	if failed == 1 {
		return "1 photo " + rest, false
	}
	return fmt.Sprintf("%d photos %s", failed, rest), false
}

// analysePhoto scores a photo, stores the result and returns the number of faces.
// On an error, the earlier result stays and the photo is analysed again next time.
func (a *App) analysePhoto(ctx context.Context, photoPath string) (int, error) {
	// Before reading, so that a change in the meantime is noticed the next time.
	info, err := os.Stat(photoPath)
	if err != nil {
		return 0, fmt.Errorf("look up photo: %w", err)
	}
	img, detail, err := a.loadPhotoForScoring(photoPath)
	if err != nil {
		return 0, fmt.Errorf("read photo: %w", err)
	}
	cs, err := a.pipeline.ExecuteWithDetail(ctx, img, detail)
	if err != nil {
		return 0, fmt.Errorf("run models: %w", err)
	}

	earlier, err := a.store.GetAIScore(photoPath)
	if err != nil {
		return 0, err
	}
	replaced := earlier != nil && fileChanged(earlier, info)
	if replaced {
		logger.Log.Debug("app: photo changed, dropping its description", "path", photoPath)
		if err := a.store.DeleteVLMDataForPhoto(photoPath); err != nil {
			return 0, err
		}
	}
	sideways := earlier != nil && analyzedSideways(photoPath, earlier.Provider)

	// The score comes last, because it marks the photo as analysed.
	kept, err := a.saveFaces(photoPath, cs, replaced, sideways)
	if err != nil {
		return 0, err
	}
	// Faces kept from a sideways reading stay unmarked, so that the photo is
	// analyzed again once it can be done properly.
	provider := cs.Provider
	if raw.IsTurned(photoPath) && (!sideways || !kept) {
		provider += uprightMark
	}
	if sideways && !kept {
		logger.Log.Debug("app: dropping the description of a sideways reading", "path", photoPath)
		if err := a.store.DeleteVLMDataForPhoto(photoPath); err != nil {
			return 0, err
		}
	}
	if err := a.store.SaveAIScore(&storage.AIScore{
		PhotoPath:         photoPath,
		OverallScore:      cs.OverallScore(a.pipeline.Weights()),
		FaceCount:         cs.FaceCount,
		Provider:          provider,
		AestheticScore:    cs.AestheticScore,
		SharpnessScore:    cs.SharpnessScore,
		BestFaceSharpness: cs.BestFaceSharp,
		FileSize:          info.Size(),
		FileModified:      info.ModTime().UnixNano(),
	}); err != nil {
		return 0, err
	}
	return len(cs.Faces), nil
}

// saveFaces replaces the stored faces of a photo with those just found. On an error,
// the earlier faces are still there. replaced means that the file was changed since
// they were found, so that someone else can be at the same place now. sideways means
// that they were found before the photo was turned upright, so that their places say
// nothing and only their looks can. kept reports that the earlier faces were left.
func (a *App) saveFaces(photoPath string, cs *scoring.CompositeScore, replaced, sideways bool) (kept bool, err error) {
	previous, err := a.store.GetFaceDetections(photoPath)
	if err != nil {
		return false, fmt.Errorf("load earlier faces: %w", err)
	}
	if !cs.Recognition && !replaced && slices.ContainsFunc(previous, func(face storage.FaceDetection) bool {
		return len(face.Embedding) > 0
	}) {
		// The new faces cannot be grouped. The photo is analysed again once the
		// recognition model is back, so until then the people stay as they are.
		logger.Log.Debug("app: keeping earlier faces without face recognition", "path", photoPath)
		return true, nil
	}

	faces := make([]storage.FaceDetection, 0, len(cs.Faces))
	for i, face := range cs.Faces {
		// Only assign sharpness to the best face; others get 0.
		eyeSharp := 0.0
		if i == cs.BestFaceIdx {
			eyeSharp = cs.BestFaceSharp
		}
		var embedding []float32
		if i < len(cs.Embeddings) {
			embedding = cs.Embeddings[i]
		}
		var person *int64
		switch {
		case sideways:
			person = mostSimilarPerson(embedding, previous)
		case replaced:
			person = earlierPerson(face.BoundingBox, similarFaces(embedding, previous))
		default:
			person = earlierPerson(face.BoundingBox, previous)
		}
		det := storage.FaceDetection{
			PhotoPath:    photoPath,
			ClusterID:    person,
			BboxX:        face.BoundingBox.Min.X,
			BboxY:        face.BoundingBox.Min.Y,
			BboxW:        face.BoundingBox.Dx(),
			BboxH:        face.BoundingBox.Dy(),
			Confidence:   face.Confidence,
			EyeSharpness: eyeSharp,
		}
		// Attach embedding if available.
		if len(embedding) > 0 {
			det.Embedding = float32SliceToBytes(embedding)
		}
		faces = append(faces, det)
	}
	if err := a.store.ReplaceFaceDetections(photoPath, faces); err != nil {
		return false, fmt.Errorf("replace faces: %w", err)
	}
	logger.Log.Debug("app: saved faces", "path", photoPath, "count", len(faces))
	return false, nil
}

// emitPhotoScored sends the current overall score of a photo to the frontend.
func (a *App) emitPhotoScored(photoPath string) {
	score, err := a.aiScore(photoPath)
	if err != nil || score == nil {
		logger.Log.Warn("app: no score to show", "path", photoPath, "error", err)
		return
	}
	a.emit("ai:photo-scored", map[string]interface{}{
		"path":      photoPath,
		"score":     score.OverallScore,
		"faceCount": score.FaceCount,
	})
}

// forwardVLMEvents relays VLM manager events to the frontend via Wails events.
func (a *App) forwardVLMEvents(events <-chan vlm.ManagerEvent) {
	for evt := range events {
		a.emit("vlm:state-change", evt)
	}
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

// GetVLMStatus returns the current VLM engine status.
func (a *App) GetVLMStatus() VLMStatus {
	if a.waitReady() != nil || a.vlmManager == nil {
		return VLMStatus{State: "unavailable"}
	}
	s := a.vlmManager.Status()
	prof := a.vlmHWProfile
	return a.vlmStatus(s, prof.Tier)
}

// StartVLMEngine starts the VLM inference engine.
func (a *App) StartVLMEngine() (err error) {
	ctx, end, err := a.begin("VLM engine start")
	if err != nil {
		return err
	}
	defer end(&err)
	if a.vlmManager == nil {
		return fmt.Errorf("VLM not initialized")
	}
	if err := a.vlmManager.EnsureRunning(ctx); err != nil {
		a.noteVLMSetupIssue(err)
		if errors.Is(err, vlm.ErrSetupIncomplete) {
			return errVLMSetupNeeded // the details are in the log
		}
		return err
	}
	a.vlmIssue.Store("") // the files passed their check after all
	return nil
}

// StopVLMEngine stops the VLM inference engine.
func (a *App) StopVLMEngine() (err error) {
	ctx, end, err := a.begin("VLM engine stop")
	if err != nil {
		return err
	}
	defer end(&err)
	if a.vlmManager == nil {
		return nil
	}
	return a.vlmManager.Stop(ctx)
}

// GetVLMRankingsForFolder returns all VLM ranking groups for a folder.
//
// Rankings of people who were hidden or merged into someone else are left out.
func (a *App) GetVLMRankingsForFolder(folderPath string) ([]storage.VLMRankingGroupRow, error) {
	rankings, err := a.store.GetVLMRankingsForFolder(folderPath)
	if err != nil {
		return nil, fmt.Errorf("load rankings: %w", err)
	}
	people, err := a.store.GetFaceClusters(folderPath)
	if err != nil {
		return nil, fmt.Errorf("load people for rankings: %w", err)
	}
	return slices.DeleteFunc(rankings, func(ranking storage.VLMRankingGroupRow) bool {
		if len(ranking.Rankings) == 0 {
			return true // The model could not rank them.
		}
		return !slices.ContainsFunc(people, func(person storage.FaceCluster) bool {
			return person.Label == ranking.GroupLabel
		})
	}), nil
}

// mustMarshalJSON marshals v to JSON, returning "[]" on error.
func mustMarshalJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// ── Helpers ─────────────────────────────────────────────────────────────────

// workerCount returns the number of worker goroutines for the scoring pool.
// Uses NumCPU/2 clamped to [1, 8].
func workerCount() int {
	n := maxInt(1, stdruntime.NumCPU()/2)
	return minInt(n, 8)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// float32SliceToBytes converts a []float32 to []byte using little-endian encoding.
func float32SliceToBytes(fs []float32) []byte {
	buf := make([]byte, len(fs)*4)
	for i, f := range fs {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}

// bytesToFloat32Slice converts a []byte back to []float32 using little-endian encoding.
func bytesToFloat32Slice(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	fs := make([]float32, len(b)/4)
	for i := range fs {
		fs[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return fs
}

// GetVLMDetailedStatus returns VLM engine status with runtime stats.
func (a *App) GetVLMDetailedStatus() VLMDetailedStatus {
	if a.waitReady() != nil || a.vlmManager == nil {
		return VLMDetailedStatus{VLMStatus: VLMStatus{State: "unavailable"}}
	}
	s := a.vlmManager.Status()
	prof := a.vlmHWProfile
	return VLMDetailedStatus{
		VLMStatus:    a.vlmStatus(s, prof.Tier),
		RestartCount: s.RestartCount,
		InferCount:   s.InferCount,
		RAMUsageMB:   s.RAMUsageMB,
	}
}

// GetAIStorageInfo returns disk usage for AI models, runtime, and scores DB.
func (a *App) GetAIStorageInfo() AIStorageInfo {
	layout, err := a.layout()
	if err != nil {
		return AIStorageInfo{}
	}
	cullsnapDir := layout.Runtime

	modelName, _ := a.store.GetConfig(vlm.ConfigKeyModelName)
	backend, _ := a.store.GetConfig(vlm.ConfigKeyBackend)

	var modelSize, runtimeSize int64
	var runtimeName string

	// Scan models directory for total model size.
	modelsDir := filepath.Join(cullsnapDir, "models")
	if entries, dirErr := os.ReadDir(modelsDir); dirErr == nil {
		for _, e := range entries {
			if info, infoErr := e.Info(); infoErr == nil {
				modelSize += info.Size()
			}
		}
	}

	// Runtime size: llama-server and its libraries, or the MLX venv.
	if backend == "mlx" {
		runtimeName = "MLX venv"
		runtimeSize = dirSizeBytes(vlm.MLXVenvPath(cullsnapDir))
	} else {
		runtimeName = "llama-server"
		runtimeSize = dirSizeBytes(vlm.LlamaServerDir(cullsnapDir))
	}

	// DB size.
	var dbSize int64
	if info, statErr := os.Stat(layout.Database()); statErr == nil {
		dbSize = info.Size()
	}

	return AIStorageInfo{
		ModelSizeMB:    modelSize / (1024 * 1024),
		RuntimeSizeMB:  runtimeSize / (1024 * 1024),
		ScoresDBSizeMB: dbSize / (1024 * 1024),
		TotalMB:        (modelSize + runtimeSize + dbSize) / (1024 * 1024),
		ModelName:      modelName,
		RuntimeName:    runtimeName,
	}
}

// dirSizeBytes returns the total size of all files in a directory tree.
func dirSizeBytes(path string) int64 {
	var total int64
	_ = filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total
}

// ClearVLMData deletes VLM scores and rankings for a specific folder.
func (a *App) ClearVLMData(folderPath string) error {
	logger.Log.Info("app: clearing VLM data", "folder", folderPath)
	return a.store.DeleteVLMDataForFolder(folderPath)
}

// ClearAllVLMData deletes all VLM scores, rankings, and token usage data.
func (a *App) ClearAllVLMData() error {
	logger.Log.Info("app: clearing all VLM data")
	return a.store.ClearAllVLMData()
}

// GetStaleVLMStatus checks if any folders have outdated VLM scores against
// the current prompt version OR the current custom-instructions hash.
func (a *App) GetStaleVLMStatus() VLMStaleStatus {
	currentHash := vlm.HashCustomInstructions(a.GetVLMCustomInstructions())
	folders, err := a.store.GetStaleVLMFolders(vlm.PromptVersion, currentHash)
	if err != nil {
		logger.Log.Warn("app: failed to check stale VLM folders", "error", err)
		return VLMStaleStatus{CurrentPrompt: vlm.PromptVersion}
	}
	return VLMStaleStatus{
		Stale:         len(folders) > 0,
		StaleFolders:  folders,
		CurrentPrompt: vlm.PromptVersion,
	}
}

// GetTokenUsageSummary returns aggregated VLM token usage statistics.
func (a *App) GetTokenUsageSummary() ([]storage.TokenUsageSummary, error) {
	return a.store.GetTokenUsageSummary()
}

// GetVLMCustomInstructions returns the persisted custom instructions for the
// VLM system prompt. Empty string when none have been set.
func (a *App) GetVLMCustomInstructions() string {
	v, _ := a.store.GetConfig(vlm.ConfigKeyCustomInstructions)
	return v
}

// SetVLMCustomInstructions sanitizes the raw user input, persists it to the
// config KV, and pushes the cleaned value into the manager so subsequent
// inferences pick it up immediately. Returns the sanitized value so the UI can
// reflect any rejected/truncated content. The next analysis run will detect a
// hash mismatch on cached scores and re-score affected photos.
func (a *App) SetVLMCustomInstructions(raw string) (string, error) {
	if err := a.waitReady(); err != nil {
		return "", err
	}
	sanitized := vlm.SanitizeCustomInstructions(raw)
	earlier, err := a.store.GetConfig(vlm.ConfigKeyCustomInstructions)
	if err != nil {
		logger.Log.Warn("app: failed to read the earlier VLM custom instructions", "error", err)
	}
	if err := a.store.SetConfig(vlm.ConfigKeyCustomInstructions, sanitized); err != nil {
		logger.Log.Error("app: failed to persist VLM custom instructions", "error", err)
		return sanitized, fmt.Errorf("persist custom instructions: %w", err)
	}
	if err != nil || sanitized != earlier {
		a.retryFailedDescriptions()
	}
	if a.vlmManager != nil {
		a.vlmManager.SetCustomInstructions(sanitized)
	}
	logger.Log.Info("app: VLM custom instructions updated",
		"length", len(sanitized),
		"truncated", len([]rune(raw)) > vlm.MaxCustomInstructionsLen,
	)
	return sanitized, nil
}
