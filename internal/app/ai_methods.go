package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/analysis"
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"fmt"
	"strconv"
)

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
	a.settingForRequest("aiScoringEnabled", strconv.FormatBool(enabled))
	return nil
}

// RunAIAnalysis starts AI scoring and clustering for all photos in a folder.
func (a *App) RunAIAnalysis(folderPath string) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	if err := a.analyzer.Preflight(a.config().AIScoringEnabled, false); err != nil {
		logger.Log.Warn("app: AI analysis not started", "folder", folderPath, "error", err)
		return err
	}

	// Never sends anything: only StartCloudRun and ContinueCloudRun do.
	return a.analyzer.Begin(folderPath, nil)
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

// GetAIScoringStatus returns the current AI scoring configuration and plugin status.
func (a *App) GetAIScoringStatus() (*analysis.AIScoringStatus, error) {
	logger.Log.Debug("app: getting AI scoring status")
	if err := a.waitReady(); err != nil {
		return nil, err
	}
	return a.analyzer.Status(a.config().AIScoringEnabled), nil
}

// CancelAIAnalysis cancels any in-progress AI analysis.
func (a *App) CancelAIAnalysis() error {
	a.analyzer.Cancel()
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
	return a.analyzer.Clear(folderPath, forgetPeople)
}

// DownloadAIModels provisions ONNX Runtime and downloads all model files,
// then initialises the plugins.
func (a *App) DownloadAIModels() (err error) {
	ctx, end, err := a.begin("AI model download")
	if err != nil {
		return err
	}
	defer end(&err)
	defer func() {
		if err == nil {
			a.broughtForRequest(actions.AskInstall)
		}
	}()
	return a.analyzer.Download(ctx)
}

// GetAIWeights returns the current score blending weights.
func (a *App) GetAIWeights() analysis.AIWeightsConfig {
	if a.waitReady() != nil {
		w := scoring.DefaultWeights()
		return analysis.AIWeightsConfig{Aesthetic: w.Aesthetic, Sharpness: w.Sharpness, Face: w.Face, Composition: w.Composition}
	}
	return a.analyzer.Weights()
}

// SetAIWeights updates the score blending weights and persists them.
func (a *App) SetAIWeights(weights analysis.AIWeightsConfig) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	return a.analyzer.SetWeights(weights)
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

// GetVLMStatus returns the current VLM engine status.
func (a *App) GetVLMStatus() analysis.VLMStatus {
	if a.waitReady() != nil {
		return analysis.VLMStatus{State: "unavailable"}
	}
	return a.engine.Status()
}

// GetVLMDetailedStatus returns VLM engine status with runtime stats.
func (a *App) GetVLMDetailedStatus() analysis.VLMDetailedStatus {
	if a.waitReady() != nil {
		return analysis.VLMDetailedStatus{VLMStatus: analysis.VLMStatus{State: "unavailable"}}
	}
	return a.engine.DetailedStatus()
}

// StartVLMEngine starts the VLM inference engine.
func (a *App) StartVLMEngine() (err error) {
	ctx, end, err := a.begin("VLM engine start")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.engine.StartEngine(ctx)
}

// StopVLMEngine stops the VLM inference engine.
func (a *App) StopVLMEngine() (err error) {
	ctx, end, err := a.begin("VLM engine stop")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.engine.StopEngine(ctx)
}

// DownloadVLMModel provisions the VLM runtime and downloads a model.
func (a *App) DownloadVLMModel(modelName string) (err error) {
	ctx, end, err := a.begin("VLM model download")
	if err != nil {
		return err
	}
	defer end(&err)
	defer func() {
		if err == nil {
			a.broughtForRequest(actions.AskInstall)
		}
	}()
	return a.engine.Download(ctx, modelName)
}

// DeleteVLMModel stops the engine, removes model files and runtime, and resets config.
func (a *App) DeleteVLMModel() (err error) {
	_, end, err := a.begin("VLM model removal")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.engine.Delete()
}

// GetAIStorageInfo returns disk usage for AI models, runtime, and scores DB.
func (a *App) GetAIStorageInfo() analysis.AIStorageInfo {
	return a.engine.StorageInfo()
}

// GetStaleVLMStatus checks if any folders have outdated VLM scores against
// the current prompt version OR the current custom-instructions hash.
func (a *App) GetStaleVLMStatus() analysis.VLMStaleStatus {
	return a.engine.StaleStatus()
}

// GetVLMCustomInstructions returns the persisted custom instructions for the
// VLM system prompt. Empty string when none have been set.
func (a *App) GetVLMCustomInstructions() string {
	return a.engine.CustomInstructions()
}

// SetVLMCustomInstructions sanitizes the raw user input, persists it and hands it
// to the engine. It returns the sanitized value so the UI can reflect any
// rejected or truncated content.
func (a *App) SetVLMCustomInstructions(raw string) (string, error) {
	if err := a.waitReady(); err != nil {
		return "", err
	}
	return a.engine.SetCustomInstructions(raw)
}
