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
	"cullsnap/internal/trace"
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

		MissingBytes: a.missingModelBytes(),
	}
	return status, nil
}

// hasModelFiles reports whether the files of all AI models are on disk, which does
// not mean that they can be loaded.
func (a *App) hasModelFiles() bool {
	return a.onDisk(a.registry.DownloadableModels())
}

// missingModelBytes returns the size of the models whose file is not on disk.
func (a *App) missingModelBytes() (size int64) {
	for _, model := range a.registry.DownloadableModels() {
		if !a.onDisk([]scoring.ModelSpec{model}) {
			size += model.Size
		}
	}
	return size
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
	// A photo that only waits for its description has no score to show.
	scores = slices.DeleteFunc(scores, func(s storage.AIScore) bool { return unmeasured(&s) })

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
	// With a provider chosen, what is left is told by EstimateCloudRun.
	if a.waitReady() != nil || !a.canDescribe() || a.cloudActive() {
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
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.RenameFaceCluster(by, int64(clusterID), label)
}

// MergeFaceClusters merges sourceID into targetID.
func (a *App) MergeFaceClusters(sourceID, targetID int) error {
	logger.Log.Info("app: merging face clusters", "source", sourceID, "target", targetID)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.MergeFaceClusters(by, int64(sourceID), int64(targetID))
}

// HideFaceCluster sets the hidden flag on a cluster.
func (a *App) HideFaceCluster(clusterID int, hidden bool) error {
	logger.Log.Info("app: hiding face cluster", "clusterID", clusterID, "hidden", hidden)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.HideFaceCluster(by, int64(clusterID), hidden)
}

// analysisPreflight returns why AI analysis cannot start, or nil if it can. The
// message is shown to the user as is. cloudReady is for a confirmed run with a
// provider, which describes photos also where the models of this computer can't
// work.
func analysisPreflight(enabled, pluginsReady, hasModelFiles, cloudReady bool) error {
	switch {
	case !enabled:
		return errors.New("AI analysis is off. Turn it on in Settings")
	case cloudReady:
		return nil
	case !pluginsReady && hasModelFiles:
		return errors.New("AI analysis can’t start, because the face and sharpness models could not be loaded. Download them again in Settings under AI, which replaces damaged files")
	case !pluginsReady:
		return errors.New("AI analysis can’t start, because the face and sharpness models are not downloaded. Download them in Settings under AI")
	default:
		return nil
	}
}

// RunAIAnalysis starts AI scoring and clustering for all photos in a folder.
func (a *App) RunAIAnalysis(folderPath string) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	if err := analysisPreflight(a.config().AIScoringEnabled, a.localScoring(), a.registry != nil && a.hasModelFiles(), false); err != nil {
		logger.Log.Warn("app: AI analysis not started", "folder", folderPath, "error", err)
		return err
	}

	// Never sends anything: only StartCloudRun and ContinueCloudRun do.
	return a.startAnalysis(folderPath, nil)
}

// startAnalysis runs the analysis of a folder as a job. cloud is the confirmed
// paid run that describes its photos, or nil.
func (a *App) startAnalysis(folderPath string, cloud *cloudRun) error {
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

	logger.Log.Info("app: starting AI analysis", "folder", folderPath, "cloud", cloud != nil)
	job := a.jobs.Start(jobAnalysis, folderPath, unitPhotos, cancel)
	job.AllowPause() // scores and descriptions are kept, and a new run skips them
	ctx = context.WithValue(ctx, analysisJobKey{}, job)
	if cloud != nil {
		ctx = context.WithValue(ctx, cloudRunKey{}, cloud)
		a.registerCloudRun(cloud, cancel)
	}

	started := a.runInBackground("AI analysis", func(context.Context) {
		defer a.analysesRunning.Add(-1)
		defer cancel()
		defer job.Finish(ctx, nil)
		// Before the job ends, so that a paused run can be continued once it shows.
		defer a.endCloudRun(cloud, job)
		a.runAIAnalysisPipeline(ctx, folderPath)
	}, func(error) {
		// The progress window only closes on an event.
		a.emit("ai:error", map[string]interface{}{
			"step":  "scoring",
			"error": "The analysis stopped because of an unexpected error. Details are in the log",
		})
	})
	if !started {
		a.endCloudRun(cloud, job)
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
	if err := a.refuseClearingDuringPaidRun(); err != nil {
		return err
	}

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
	// The scores stay until they are replaced, because a photo that cannot be
	// analysed this time, or is not reached before a cancel, would lose its people.
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.OutdateAIData(by, folderPath, forgetPeople, localDescriptions()); err != nil {
		logger.Log.Error("app: failed to mark AI data as outdated", "error", err)
		return fmt.Errorf("clear AI data: %w", err)
	}
	if err := a.forgetMissingPhotos(by, folderPath); err != nil {
		return err
	}
	return a.clearFacePictures()
}

// localDescriptions is what can be made again without paying.
func localDescriptions() storage.LocalDescriptions {
	return storage.LocalDescriptions{Backends: vlm.LocalBackends(), Models: vlm.LocalModelNames()}
}

// refuseClearingDuringPaidRun keeps data from being deleted under a run that
// sends photos to a provider, which would go on to pay for what was just cleared.
func (a *App) refuseClearingDuringPaidRun() error {
	if !a.paidRunGoing() {
		return nil
	}
	logger.Log.Warn("app: refused to clear AI data while photos are sent to a provider")
	return userError("Photos are being described by an AI provider. Stop that run, or wait until it ends")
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
func (a *App) forgetMissingPhotos(by trace.By, folderPath string) error {
	scores, err := a.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return fmt.Errorf("load scores: %w", err)
	}
	for i := range scores {
		if _, err := os.Stat(scores[i].PhotoPath); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		logger.Log.Debug("app: forgetting missing photo", "path", scores[i].PhotoPath)
		if err := a.store.DeleteAIDataForPhoto(by, scores[i].PhotoPath, trace.WhyPhotoGone); err != nil {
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
	cloud := cloudRunOf(ctx)
	if cloud != nil {
		if err := a.prepareCloudRun(cloud); err != nil {
			logger.Log.Error("app: the paid run could not start", "folder", folderPath, "error", err)
			a.failAnalysis(ctx, "scanning", "The analysis could not start. Details are in the log")
			return
		}
	}
	// With a provider chosen, only a confirmed run describes photos, and it uses
	// that provider. The engine on this computer stays out.
	withCloud := cloud != nil || a.cloudActive()
	// Without the models of this computer, such a run only describes: nothing is
	// scored or grouped, and what is stored of both stays.
	describeOnly := cloud != nil && cloud.describeOnly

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
		if !describeOnly && a.needsAnalysis(photos[i].Path) {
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

	var scored, faces, clusterCount int
	// The run of the models that score and group, as part of which a description
	// is made. Without them there is none.
	var scoring trace.By
	if !describeOnly {
		var model string
		if a.pipeline != nil {
			model = a.pipeline.Provider()
		}
		if scoring, err = a.startRun(trace.RunScore, ownMaker(model), folderPath, "", trace.By{}); err != nil {
			logger.Log.Error("app: the analysis is not recorded, so it does not start", "folder", folderPath, "error", err)
			a.failAnalysis(ctx, "scanning", "The analysis could not start. Details are in the log")
			return
		}
		outcome := trace.OutcomeFailed
		if len(toScore) > 0 {
			var ok bool
			if scored, faces, ok = a.scorePhotos(ctx, scoring, toScore, total-len(toScore)); !ok {
				a.endRun(ctx, scoring, outcome, scored)
				return
			}
		}

		// Step 4: Cluster faces.
		clusterCount = a.groupFaces(ctx, scoring, folderPath)
		outcome = trace.OutcomeDone
		if scored < len(toScore) {
			outcome = trace.OutcomePartial
		}
		a.endRun(ctx, scoring, outcome, scored)
	} else if by, err := a.store.CullSnap(); err != nil {
		logger.Log.Warn("app: outdated comparisons stay", "error", err)
	} else {
		a.removeOutdatedRankings(by, folderPath)
	}

	// A model that was set up but no longer works must not look like a run
	// without descriptions; never having chosen one is fine.
	if issue := a.vlmSetupIssue(); issue != "" && !withCloud {
		a.failAIStep(ctx, "describe", issue)
	}

	worked := toScore
	described := 0
	var missing missingDescriptions
	var paid *AIPaidResult
	if cloud != nil {
		var sent []model.Photo
		described, missing, sent = a.runCloudSteps(ctx, folderPath, cloud, scoring)
		paid = cloud.paidResult()
		if len(toScore) == 0 {
			worked = sent
		}
	} else if !withCloud && a.canDescribe() {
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
			described, engineOK = a.runVLMStage4(ctx, folderPath, toDescribe, plan, &engineUsed, scoring)
		}

		// Step 6: VLM Stage 5 — Pairwise ranking. People are ranked across the whole
		// folder, so its size decides. Skipped after an engine failure, since another
		// start would block again.
		folderPlan := vlm.BuildExecutionPlan(total, a.vlmHWProfile.Tier)
		if engineOK && ctx.Err() == nil && folderPlan.Stage5Count > 0 {
			a.runVLMStage5(ctx, folderPath, &engineUsed, scoring)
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
		Paid:          paid,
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

// groupFaces groups the faces of a folder by person and says how it went.
func (a *App) groupFaces(ctx context.Context, by trace.By, folderPath string) int {
	a.emitAIStep(ctx, "ai:step-started", AIStepEvent{Step: "clustering", Total: 0})
	clusterCount := a.runFaceClustering(by, folderPath)
	a.removeOutdatedRankings(by, folderPath)
	if a.recognitionDamaged() {
		logger.Log.Warn("app: people were not recognised, because the model could not be loaded")
		a.failAIStep(ctx, "clustering", "New faces could not be grouped by person, because the face model could not be loaded. Download the models again in Settings under AI, which replaces damaged files")
	} else {
		a.emitAIStep(ctx, "ai:step-completed", AIStepEvent{Step: "clustering", Total: clusterCount})
	}
	return clusterCount
}

// scorePhotos runs the ONNX models on photos and returns how many worked and how
// many faces they have. skipped is the number of photos in the folder that already
// had a score. ok is false if the run ended here, which the frontend knows by then;
// the counts then say what was saved before it ended.
func (a *App) scorePhotos(ctx context.Context, by trace.By, toScore []model.Photo, skipped int) (photoCount, faceCount int, ok bool) {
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
					saved = a.scoreAndSavePhoto(ctx, by, toScore[idx].Path, &scored, &totalFaces)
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
		return int(scored), int(totalFaces), false
	}

	message, stop := scoringFailure(int(failed), int(scored), skipped)
	if stop {
		logger.Log.Error("app: no photo could be analysed", "photos", len(toScore))
		a.failAnalysis(ctx, "scoring", message)
		return int(scored), int(totalFaces), false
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
	by trace.By,
	photoPath string,
	scored, totalFaces *int64,
) bool {
	faceCount, err := a.analysePhoto(ctx, by, photoPath)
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
func (a *App) analysePhoto(ctx context.Context, by trace.By, photoPath string) (int, error) {
	// Before reading, so that a change in the meantime is noticed the next time.
	info, err := os.Stat(photoPath)
	if err != nil {
		return 0, fmt.Errorf("look up photo: %w", err)
	}
	img, detail, err := a.loadPhotoForScoring(ctx, photoPath)
	if err != nil {
		return 0, fmt.Errorf("read photo: %w", err)
	}
	cs, err := a.pipeline.ExecuteWithDetail(ctx, img, detail)
	if err != nil {
		return 0, fmt.Errorf("run models: %w", err)
	}

	earlier, err := a.dropOutdatedDescription(by, photoPath, info)
	if err != nil {
		return 0, err
	}
	replaced := earlier != nil && fileChanged(earlier, info)
	sideways := earlier != nil && analyzedSideways(photoPath, earlier.Provider)

	// The score comes last, because it marks the photo as analysed.
	kept, err := a.saveFaces(by, photoPath, cs, replaced, sideways)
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
		if err := a.store.DeleteVLMDataForPhoto(by, photoPath, trace.WhyOutdated); err != nil {
			return 0, err
		}
	}
	if err := a.store.SaveAIScore(by, &storage.AIScore{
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

// dropOutdatedDescription deletes the description of a photo that was changed
// since its row was stored, and returns that row, or nil.
func (a *App) dropOutdatedDescription(by trace.By, photoPath string, info os.FileInfo) (*storage.AIScore, error) {
	earlier, err := a.store.GetAIScore(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load the earlier score: %w", err)
	}
	if earlier != nil && fileChanged(earlier, info) {
		logger.Log.Debug("app: photo changed, dropping its description", "path", photoPath)
		if err := a.store.DeleteVLMDataForPhoto(by, photoPath, trace.WhyFileChanged); err != nil {
			return nil, fmt.Errorf("failed to drop the outdated description: %w", err)
		}
	}
	return earlier, nil
}

// saveFaces replaces the stored faces of a photo with those just found. On an error,
// the earlier faces are still there. replaced means that the file was changed since
// they were found, so that someone else can be at the same place now. sideways means
// that they were found before the photo was turned upright, so that their places say
// nothing and only their looks can. kept reports that the earlier faces were left.
func (a *App) saveFaces(by trace.By, photoPath string, cs *scoring.CompositeScore, replaced, sideways bool) (kept bool, err error) {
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
			EyeBlink:     storage.EyeBlinkNotChecked,
		}
		if i < len(cs.EyeBlink) {
			det.EyeBlink = cs.EyeBlink[i] // EyesNotJudged is EyeBlinkNotJudged
		}
		// Attach embedding if available.
		if len(embedding) > 0 {
			det.Embedding = float32SliceToBytes(embedding)
		}
		faces = append(faces, det)
	}
	if err := a.store.ReplaceFaceDetections(by, photoPath, faces, closedEyes(faces)); err != nil {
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

		PaidDescriptions: a.paidDescriptions(),
	}
}

// paidDescriptions is 0 when they can't be counted: the dialog that shows it
// has to open all the same.
func (a *App) paidDescriptions() int {
	paid, err := a.store.CountPaidDescriptions(localDescriptions())
	if err != nil {
		logger.Log.Warn("app: failed to count paid descriptions", "error", err)
	}
	return paid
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
	if err := a.refuseClearingDuringPaidRun(); err != nil {
		return err
	}
	logger.Log.Info("app: clearing VLM data", "folder", folderPath)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.DeleteVLMDataForFolder(by, folderPath)
}

// ClearAllVLMData deletes all VLM scores, rankings, and token usage data.
func (a *App) ClearAllVLMData() error {
	if err := a.refuseClearingDuringPaidRun(); err != nil {
		return err
	}
	logger.Log.Info("app: clearing all VLM data")
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.ClearAllVLMData(by); err != nil {
		return err
	}
	a.usageChanged() // the counts of this computer went with it
	return nil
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
