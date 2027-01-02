package analysis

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

// unitBytes is the unit of a download's job, as the window knows it.
const unitBytes = "bytes"

// JobVLMModel is the kind of the job that downloads a description model.
const JobVLMModel = "vlm-model-download"

const (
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

// SetupIssue returns why the chosen model cannot be used, or "" if there is
// no problem or no model was ever chosen.
func (e *Engine) SetupIssue() string {
	issue, _ := e.issue.Load().(string)
	return issue
}

// CanDescribe reports whether an analysis may use the photo description model. With
// a known problem it may not, because each try would read gigabytes to find it again.
// A new setup, or a start in Settings that works, clears the problem.
func (e *Engine) CanDescribe() bool {
	return e.manager != nil && e.manager.HasProvider() && e.SetupIssue() == ""
}

// NoteSetupIssue remembers a failed start that only a new setup can fix, so that
// Settings offers one. Setting up again replaces files that do not match.
func (e *Engine) NoteSetupIssue(err error) {
	if !errors.Is(err, vlm.ErrSetupIncomplete) {
		return
	}
	logger.Log.Error("analysis: photo description files are not usable", "error", err)
	e.issue.Store(vlmSetupIssueMessage)
}

// status adds the setup state to the manager's status.
func (e *Engine) status(s vlm.ManagerStatus) VLMStatus {
	status := statusFromManager(s, e.profile.Tier)
	status.SetupIssue = e.SetupIssue()
	return status
}

// restore gives the manager the model chosen in an earlier session. The
// choice is saved but the provider only lives in memory, so without this every
// restart would silently turn photo descriptions off.
func (e *Engine) restore(cullsnapDir string) {
	name, err := e.store.GetConfig(vlm.ConfigKeyModelName)
	if err != nil {
		logger.Log.Error("analysis: failed to read the saved VLM model", "error", err)
		return
	}
	if name == "" {
		logger.Log.Debug("analysis: no VLM model configured")
		return
	}
	backend, err := e.store.GetConfig(vlm.ConfigKeyBackend)
	if err != nil {
		logger.Log.Error("analysis: failed to read the saved VLM backend", "error", err)
		return
	}
	if err := e.useVLMModel(cullsnapDir, name, backend); err != nil {
		logger.Log.Warn("analysis: saved VLM model cannot be used", "model", name, "backend", backend, "error", err)
		e.issue.Store(vlmSetupIssueMessage)
	}
}

// useVLMModel switches the manager to an installed model. The engine itself
// starts on first use, so this is cheap.
func (e *Engine) useVLMModel(cullsnapDir, name, backend string) error {
	provider, entry, err := vlm.OpenModel(cullsnapDir, name, backend, func(percent int) {
		e.work.Emit("vlm:model-check", percent)
	})
	if err != nil {
		return fmt.Errorf("open VLM model: %w", err)
	}
	if err := e.manager.ReplaceProvider(e.work.Context(), provider); err != nil {
		return fmt.Errorf("switch VLM model: %w", err)
	}
	e.manager.UpdateConfig(func(cfg *vlm.ManagerConfig) {
		cfg.ModelName = entry.Name
		cfg.PreferredBackend = entry.Backend
	})
	e.issue.Store("")
	logger.Log.Info("analysis: VLM model configured", "model", entry.Name, "variant", entry.Variant, "backend", entry.Backend)
	return nil
}

// lockSetup reserves the model files for one install or removal. It fails
// instead of waiting, because the caller is a button and a download can take an
// hour. The caller must unlock setupMu when it succeeds.
func (e *Engine) lockSetup() error {
	if e.analysisRunning() {
		return errVLMAnalysisBusy
	}
	if !e.setupMu.TryLock() {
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

// Download provisions the runtime of the engine, downloads a model and switches to it.
func (e *Engine) Download(ctx context.Context, modelName string) (err error) {
	logger.Log.Info("analysis: downloading VLM model", "model", modelName)
	if e.manager == nil {
		return errors.New("VLM not initialized")
	}
	entry, err := installableVLMModel(modelName, vlm.RecommendBackend(e.profile))
	if err != nil {
		return err
	}
	layout, err := e.layout()
	if err != nil {
		return err
	}
	cullsnapDir := layout.Runtime

	if err := e.lockSetup(); err != nil {
		return err
	}
	defer e.setupMu.Unlock()
	job := e.jobs.Start(JobVLMModel, "", unitBytes, nil)
	defer job.Finish(ctx, &err)

	var lastEvent time.Time
	err = vlm.Install(ctx, cullsnapDir, entry, func(p vlm.InstallProgress) {
		job.Progress(p.Downloaded, p.Total, p.Stage)
		if p.Downloaded < p.Total && time.Since(lastEvent) < vlmProgressInterval {
			return
		}
		lastEvent = time.Now()
		e.work.Emit("vlm:download-progress", map[string]interface{}{
			"stage": p.Stage, "downloaded": p.Downloaded, "total": p.Total,
		})
	})
	if err != nil {
		logger.Log.Error("analysis: VLM model install failed", "model", modelName, "error", err)
		return fmt.Errorf("install model: %w", err)
	}
	return e.activateVLMModel(cullsnapDir, entry)
}

// activateVLMModel makes an installed model the chosen one. The choice is saved
// first, so that hours of downloading still count after the next start if the
// engine is too busy to switch now.
func (e *Engine) activateVLMModel(cullsnapDir string, entry vlm.ModelEntry) error {
	if err := e.saveVLMModelChoice(entry.Name, entry.Variant, entry.Backend, "true"); err != nil {
		return err
	}
	// An analysis may have started during the download. Switching stops the
	// engine, which would cost it the remaining descriptions.
	if err := e.waitForAnalyses(e.work.Context()); err != nil {
		return fmt.Errorf("wait for AI analysis: %w", err)
	}
	if err := e.useVLMModel(cullsnapDir, entry.Name, entry.Backend); err != nil {
		return err
	}
	e.RetryFailedDescriptions()
	return nil
}

// RetryFailedDescriptions lets the next analysis try photos again that it had given
// up on, because another model or other instructions may work for them.
func (e *Engine) RetryFailedDescriptions() {
	if err := e.store.ResetDescribeFailures(); err != nil {
		logger.Log.Warn("analysis: photos without a description are not tried again", "error", err)
	}
}

// waitForAnalyses blocks until no AI analysis is running.
func (e *Engine) waitForAnalyses(ctx context.Context) error {
	if !e.analysisRunning() {
		return nil
	}
	logger.Log.Info("analysis: waiting for the AI analysis before switching models")
	ticker := time.NewTicker(vlmProgressInterval)
	defer ticker.Stop()
	for e.analysisRunning() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// saveVLMModelChoice records which model to restore at the next start.
func (e *Engine) saveVLMModelChoice(name, variant, backend, setupComplete string) error {
	settings := []struct{ key, value string }{
		{vlm.ConfigKeyModelName, name},
		{vlm.ConfigKeyModelVariant, variant},
		{vlm.ConfigKeyBackend, backend},
		{vlm.ConfigKeySetupComplete, setupComplete},
	}
	for _, setting := range settings {
		if err := e.store.SetConfig(setting.key, setting.value); err != nil {
			logger.Log.Error("analysis: failed to save VLM setting", "key", setting.key, "error", err)
			return fmt.Errorf("save model choice: %w", err)
		}
	}
	return nil
}

// Delete stops the engine, removes the model files and the runtime, and forgets the choice.
func (e *Engine) Delete() error {
	layout, err := e.layout()
	if err != nil {
		return err
	}
	return e.deleteVLMModel(layout.Runtime)
}

func (e *Engine) deleteVLMModel(cullsnapDir string) error {
	logger.Log.Info("analysis: deleting VLM model and runtime")

	if err := e.lockSetup(); err != nil {
		return err
	}
	defer e.setupMu.Unlock()

	// Forget the model before touching its files, so a failure halfway leaves
	// leftovers on disk rather than a setup that points at missing files.
	if e.manager != nil {
		if err := e.manager.ReplaceProvider(e.work.Context(), nil); err != nil {
			return fmt.Errorf("stop VLM engine: %w", err)
		}
	}
	if err := e.saveVLMModelChoice("", "", "", "false"); err != nil {
		return err
	}
	e.issue.Store("")

	err := errors.Join(
		vlm.RemoveModels(cullsnapDir),
		vlm.RemoveLlamaServer(cullsnapDir),
		os.RemoveAll(vlm.MLXVenvPath(cullsnapDir)),
		os.RemoveAll(filepath.Dir(vlm.MLXModelPath(cullsnapDir, "model"))),
	)
	if err != nil {
		logger.Log.Error("analysis: some VLM files could not be deleted", "error", err)
		return fmt.Errorf("delete model files: %w", err)
	}
	logger.Log.Info("analysis: VLM model and runtime deleted")
	return nil
}

// ImagePath returns the image to send for a photo: its cached thumbnail,
// created if needed. Originals are not an option, since the engine cannot read
// RAW or HEIC files and full-size photos exceed the request limit.
func (e *Engine) ImagePath(photoPath string) (string, error) {
	if e.thumbs() == nil {
		return "", errors.New("thumbnail cache is not available")
	}
	info, err := os.Stat(photoPath)
	if err != nil {
		return "", fmt.Errorf("stat photo: %w", err)
	}
	thumbPath, err := e.thumbs().GenerateThumbnail(photoPath, info.ModTime())
	if err != nil {
		return "", fmt.Errorf("get thumbnail: %w", err)
	}
	return thumbPath, nil
}
