package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	// Response limits. A typical description needs about 120 tokens and a ranking
	// of five photos about 260; a reply that is cut off is not valid JSON and
	// loses the whole result, so both leave ample room.
	vlmDescribeTokens = 512
	vlmRankTokens     = 1024

	// vlmProgressInterval keeps a multi-gigabyte download from flooding the
	// webview with an event for every chunk.
	vlmProgressInterval = 200 * time.Millisecond

	vlmSetupIssueMessage = "The photo description model needs to be set up again in Settings, because its files are missing, damaged or from an older version."
)

var (
	errVLMSetupNeeded  = errors.New("the photo description model needs to be set up again, because its files are missing, damaged or from an older version")
	errVLMSetupBusy    = errors.New("the photo description model is already being set up or removed")
	errVLMAnalysisBusy = errors.New("an AI analysis is still running. Wait for it to finish or cancel it, then try again")
)

// vlmSetupIssue returns why the chosen model cannot be used, or "" if there is
// no problem or no model was ever chosen.
func (a *App) vlmSetupIssue() string {
	issue, _ := a.vlmIssue.Load().(string)
	return issue
}

// canDescribe reports whether an analysis may use the photo description model. With
// a known problem it may not, because each try would read gigabytes to find it again.
// A new setup, or a start in Settings that works, clears the problem.
func (a *App) canDescribe() bool {
	return a.vlmManager != nil && a.vlmManager.HasProvider() && a.vlmSetupIssue() == ""
}

// noteVLMSetupIssue remembers a failed start that only a new setup can fix, so that
// Settings offers one. Setting up again replaces files that do not match.
func (a *App) noteVLMSetupIssue(err error) {
	if !errors.Is(err, vlm.ErrSetupIncomplete) {
		return
	}
	logger.Log.Error("app: photo description files are not usable", "error", err)
	a.vlmIssue.Store(vlmSetupIssueMessage)
}

// vlmStatus adds the setup state to the manager's status.
func (a *App) vlmStatus(s vlm.ManagerStatus, tier vlm.HardwareTier) VLMStatus {
	status := vlmStatusFromManager(s, tier)
	status.SetupIssue = a.vlmSetupIssue()
	return status
}

// restoreVLMModel gives the manager the model chosen in an earlier session. The
// choice is saved but the provider only lives in memory, so without this every
// restart would silently turn photo descriptions off.
func (a *App) restoreVLMModel(cullsnapDir string) {
	name, err := a.store.GetConfig(vlm.ConfigKeyModelName)
	if err != nil {
		logger.Log.Error("app: failed to read the saved VLM model", "error", err)
		return
	}
	if name == "" {
		logger.Log.Debug("app: no VLM model configured")
		return
	}
	backend, err := a.store.GetConfig(vlm.ConfigKeyBackend)
	if err != nil {
		logger.Log.Error("app: failed to read the saved VLM backend", "error", err)
		return
	}
	if err := a.useVLMModel(cullsnapDir, name, backend); err != nil {
		logger.Log.Warn("app: saved VLM model cannot be used", "model", name, "backend", backend, "error", err)
		a.vlmIssue.Store(vlmSetupIssueMessage)
	}
}

// useVLMModel switches the manager to an installed model. The engine itself
// starts on first use, so this is cheap.
func (a *App) useVLMModel(cullsnapDir, name, backend string) error {
	provider, entry, err := vlm.OpenModel(cullsnapDir, name, backend, func(percent int) {
		a.emit("vlm:model-check", percent)
	})
	if err != nil {
		return fmt.Errorf("open VLM model: %w", err)
	}
	if err := a.vlmManager.ReplaceProvider(a.appContext(), provider); err != nil {
		return fmt.Errorf("switch VLM model: %w", err)
	}
	a.vlmManager.UpdateConfig(func(cfg *vlm.ManagerConfig) {
		cfg.ModelName = entry.Name
		cfg.PreferredBackend = entry.Backend
	})
	a.vlmIssue.Store("")
	logger.Log.Info("app: VLM model configured", "model", entry.Name, "variant", entry.Variant, "backend", entry.Backend)
	return nil
}

// lockVLMSetup reserves the model files for one install or removal. It fails
// instead of waiting, because the caller is a button and a download can take an
// hour. The caller must unlock vlmSetupMu when it succeeds.
func (a *App) lockVLMSetup() error {
	if a.analysesRunning.Load() > 0 {
		return errVLMAnalysisBusy
	}
	if !a.vlmSetupMu.TryLock() {
		return errVLMSetupBusy
	}
	return nil
}

// installableVLMModel finds the entry to install, preferring the backend that
// suits the hardware but settling for any that can be installed.
func installableVLMModel(name, preferredBackend string) (vlm.ModelEntry, error) {
	for _, backend := range []string{preferredBackend, "llamacpp", "mlx"} {
		if entry, ok := vlm.LookupModel(name, backend); ok && entry.Available {
			return entry, nil
		}
	}
	return vlm.ModelEntry{}, fmt.Errorf("model %q is not available", name)
}

// DownloadVLMModel provisions the VLM runtime and downloads a model.
func (a *App) DownloadVLMModel(modelName string) (err error) {
	ctx, end, err := a.begin("VLM model download")
	if err != nil {
		return err
	}
	defer end(&err)
	logger.Log.Info("app: downloading VLM model", "model", modelName)

	if a.vlmManager == nil {
		return errors.New("VLM not initialized")
	}
	entry, err := installableVLMModel(modelName, vlm.RecommendBackend(a.vlmHWProfile))
	if err != nil {
		return err
	}
	layout, err := a.layout()
	if err != nil {
		return err
	}
	cullsnapDir := layout.Runtime

	if err := a.lockVLMSetup(); err != nil {
		return err
	}
	defer a.vlmSetupMu.Unlock()
	job := a.jobs.Start(jobVLMModel, "", unitBytes, nil)
	defer job.Finish(ctx, &err)

	var lastEvent time.Time
	err = vlm.Install(ctx, cullsnapDir, entry, func(p vlm.InstallProgress) {
		job.Progress(p.Downloaded, p.Total, p.Stage)
		if p.Downloaded < p.Total && time.Since(lastEvent) < vlmProgressInterval {
			return
		}
		lastEvent = time.Now()
		a.emit("vlm:download-progress", map[string]interface{}{
			"stage": p.Stage, "downloaded": p.Downloaded, "total": p.Total,
		})
	})
	if err != nil {
		logger.Log.Error("app: VLM model install failed", "model", modelName, "error", err)
		return fmt.Errorf("install model: %w", err)
	}
	return a.activateVLMModel(cullsnapDir, entry)
}

// activateVLMModel makes an installed model the chosen one. The choice is saved
// first, so that hours of downloading still count after the next start if the
// engine is too busy to switch now.
func (a *App) activateVLMModel(cullsnapDir string, entry vlm.ModelEntry) error {
	if err := a.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		return err
	}
	// An analysis may have started during the download. Switching stops the
	// engine, which would cost it the remaining descriptions.
	if err := a.waitForAnalyses(a.appContext()); err != nil {
		return fmt.Errorf("wait for AI analysis: %w", err)
	}
	if err := a.useVLMModel(cullsnapDir, entry.Name, entry.Backend); err != nil {
		return err
	}
	a.retryFailedDescriptions()
	return nil
}

// retryFailedDescriptions lets the next analysis try photos again that it had given
// up on, because another model or other instructions may work for them.
func (a *App) retryFailedDescriptions() {
	if err := a.store.ResetDescribeFailures(); err != nil {
		logger.Log.Warn("app: photos without a description are not tried again", "error", err)
	}
}

// waitForAnalyses blocks until no AI analysis is running.
func (a *App) waitForAnalyses(ctx context.Context) error {
	if a.analysesRunning.Load() == 0 {
		return nil
	}
	logger.Log.Info("app: waiting for the AI analysis before switching models")
	ticker := time.NewTicker(vlmProgressInterval)
	defer ticker.Stop()
	for a.analysesRunning.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// saveVLMModelChoice records which model to restore at the next start.
func (a *App) saveVLMModelChoice(name, variant, backend, setupComplete string) error {
	settings := []struct{ key, value string }{
		{vlm.ConfigKeyModelName, name},
		{vlm.ConfigKeyModelVariant, variant},
		{vlm.ConfigKeyBackend, backend},
		{vlm.ConfigKeySetupComplete, setupComplete},
	}
	for _, setting := range settings {
		if err := a.store.SetConfig(setting.key, setting.value); err != nil {
			logger.Log.Error("app: failed to save VLM setting", "key", setting.key, "error", err)
			return fmt.Errorf("save model choice: %w", err)
		}
	}
	return nil
}

// DeleteVLMModel stops the engine, removes model files and runtime, and resets config.
func (a *App) DeleteVLMModel() (err error) {
	_, end, err := a.begin("VLM model removal")
	if err != nil {
		return err
	}
	defer end(&err)
	layout, err := a.layout()
	if err != nil {
		return err
	}
	return a.deleteVLMModel(layout.Runtime)
}

func (a *App) deleteVLMModel(cullsnapDir string) error {
	logger.Log.Info("app: deleting VLM model and runtime")

	if err := a.lockVLMSetup(); err != nil {
		return err
	}
	defer a.vlmSetupMu.Unlock()

	// Forget the model before touching its files, so a failure halfway leaves
	// leftovers on disk rather than a setup that points at missing files.
	if a.vlmManager != nil {
		if err := a.vlmManager.ReplaceProvider(a.appContext(), nil); err != nil {
			return fmt.Errorf("stop VLM engine: %w", err)
		}
	}
	if err := a.saveVLMModelChoice("", "", "", "false"); err != nil {
		return err
	}
	a.vlmIssue.Store("")

	err := errors.Join(
		vlm.RemoveModels(cullsnapDir),
		vlm.RemoveLlamaServer(cullsnapDir),
		os.RemoveAll(vlm.MLXVenvPath(cullsnapDir)),
		os.RemoveAll(filepath.Dir(vlm.MLXModelPath(cullsnapDir, "model"))),
	)
	if err != nil {
		logger.Log.Error("app: some VLM files could not be deleted", "error", err)
		return fmt.Errorf("delete model files: %w", err)
	}
	logger.Log.Info("app: VLM model and runtime deleted")
	return nil
}

// vlmImagePath returns the image to send for a photo: its cached thumbnail,
// created if needed. Originals are not an option, since the engine cannot read
// RAW or HEIC files and full-size photos exceed the request limit.
func (a *App) vlmImagePath(photoPath string) (string, error) {
	if a.thumbCache == nil {
		return "", errors.New("thumbnail cache is not available")
	}
	info, err := os.Stat(photoPath)
	if err != nil {
		return "", fmt.Errorf("stat photo: %w", err)
	}
	thumbPath, err := a.thumbCache.GenerateThumbnail(photoPath, info.ModTime())
	if err != nil {
		return "", fmt.Errorf("get thumbnail: %w", err)
	}
	return thumbPath, nil
}
