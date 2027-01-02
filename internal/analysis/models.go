package analysis

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// AIScoringStatus contains the current state of AI scoring.
type AIScoringStatus struct {
	Enabled   bool                   `json:"enabled"`
	Plugins   []scoring.PluginStatus `json:"plugins"`
	Ready     bool                   `json:"ready"`
	HasModels bool                   `json:"hasModels"`
	// MissingBytes is the size of the models that a download would still fetch.
	MissingBytes int64 `json:"missingBytes"`
}

// Start registers the models and loads those that are installed. A second call
// does nothing, as the window can be reloaded.
func (r *Runner) Start(cullsnapDir string) {
	if r.registry != nil {
		return
	}
	registry := scoring.NewRegistry()
	if detector, err := scoring.NewFaceDetectorPlugin(cullsnapDir); err == nil {
		registry.Register(detector)
	}
	if embedder, err := scoring.NewFaceEmbedderPlugin(cullsnapDir); err == nil {
		registry.Register(embedder)
	}
	if eyes, err := scoring.NewEyeStatePlugin(cullsnapDir); err == nil {
		registry.Register(eyes)
	}
	registry.Register(&scoring.SharpnessPlugin{})

	// Try init with existing runtime.
	if libPath, err := scoring.InstalledONNXRuntime(cullsnapDir); err != nil {
		logger.Log.Info("analysis: ONNX Runtime not loaded", "reason", err)
	} else if initErr := registry.InitAll(libPath); initErr != nil {
		logger.Log.Warn("analysis: AI models not loaded", "error", initErr)
	}
	r.Use(registry, scoring.NewPipeline(registry))
	r.loadWeights()
}

// Use sets the models that score photos.
func (r *Runner) Use(registry *scoring.Registry, pipeline *scoring.Pipeline) {
	r.registry, r.pipeline = registry, pipeline
}

// Preflight returns why an analysis cannot start, or nil if it can. The message
// is shown to the person as is. cloudReady is for a confirmed run with a
// provider, which describes photos also where the models of this computer can't
// work.
func (r *Runner) Preflight(enabled, cloudReady bool) error {
	return preflight(enabled, r.LocalScoring(), r.registry != nil && r.hasModelFiles(), cloudReady)
}

// Status returns the state of the models. enabled is the person's setting.
func (r *Runner) Status(enabled bool) *AIScoringStatus {
	if r.registry == nil {
		return &AIScoringStatus{Enabled: enabled}
	}

	statuses := r.registry.PluginStatuses()
	status := &AIScoringStatus{
		Enabled:   enabled,
		Plugins:   statuses,
		Ready:     r.registry.Available(),
		HasModels: r.hasModelFiles(),

		MissingBytes: r.missingModelBytes(),
	}
	return status
}

// hasModelFiles reports whether the files of all AI models are on disk, which
// does not mean that they can be loaded.
func (r *Runner) hasModelFiles() bool {
	return r.onDisk(r.registry.DownloadableModels())
}

// missingModelBytes returns the size of the models whose file is not on disk.
func (r *Runner) missingModelBytes() (size int64) {
	for _, model := range r.registry.DownloadableModels() {
		if !r.onDisk([]scoring.ModelSpec{model}) {
			size += model.Size
		}
	}
	return size
}

// recognitionDamaged reports whether the face recognition model was downloaded but
// is not in use. Photos are still scored then, so nothing else would tell the user.
func (r *Runner) recognitionDamaged() bool {
	for _, plugin := range r.registry.GetByCategory(scoring.CategoryRecognition) {
		if !plugin.Available() && r.onDisk(plugin.Models()) {
			return true
		}
	}
	return false
}

// onDisk reports whether the files of all given models exist.
func (r *Runner) onDisk(models []scoring.ModelSpec) bool {
	layout, err := r.layout()
	if err != nil {
		logger.Log.Warn("analysis: failed to find the model folder for model check", "error", err)
		return false
	}
	for _, m := range models {
		if _, err := os.Stat(filepath.Join(layout.Runtime, "models", m.Filename)); err != nil {
			return false
		}
	}
	return true
}

// preflight returns why AI analysis cannot start, or nil if it can. The
// message is shown to the user as is. cloudReady is for a confirmed run with a
// provider, which describes photos also where the models of this computer can't
// work.
func preflight(enabled, pluginsReady, hasModelFiles, cloudReady bool) error {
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

// Download provisions ONNX Runtime and downloads all model files, then
// initialises the plugins.
func (r *Runner) Download(ctx context.Context) (err error) {
	logger.Log.Info("analysis: downloading AI models and runtime")
	if r.registry == nil {
		return fmt.Errorf("plugin registry not initialized")
	}
	job := r.jobs.Start(JobAIModels, "", unitBytes, nil)
	defer job.Finish(ctx, &err)

	layout, err := r.layout()
	if err != nil {
		return err
	}
	cullsnapDir := layout.Runtime

	// Step 1: Provision ONNX Runtime shared library.
	libPath, err := scoring.ProvisionONNXRuntime(ctx, cullsnapDir)
	if err != nil {
		return fmt.Errorf("provision ONNX Runtime: %w", err)
	}
	logger.Log.Info("analysis: ONNX Runtime provisioned", "path", libPath)

	// Step 2: Download all model files via a shared ModelManager.
	// This manager uses the same directory (~/.cullsnap/models/) that each plugin's
	// own ModelManager references, so InitAll below will find the files correctly.
	mm, mmErr := scoring.NewModelManager(cullsnapDir)
	if mmErr != nil {
		return fmt.Errorf("create model manager: %w", mmErr)
	}
	allModels := r.registry.DownloadableModels()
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
	logger.Log.Info("analysis: all models downloaded and verified", "count", len(allModels))

	// Step 3: Initialise all plugins with the provisioned runtime.
	if initErr := r.registry.InitAll(libPath); initErr != nil {
		return fmt.Errorf("init plugins: %w", initErr)
	}

	logger.Log.Info("analysis: AI models and runtime ready")
	return nil
}
