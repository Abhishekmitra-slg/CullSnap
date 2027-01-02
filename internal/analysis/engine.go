package analysis

import (
	"context"
	"cullsnap/internal/describe"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"cullsnap/internal/work"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// EngineStore is what the engine needs of the database.
type EngineStore interface {
	GetConfig(key string) (string, error)
	SetConfig(key, value string) error
	ResetDescribeFailures() error
	CountPaidDescriptions(local storage.LocalDescriptions) (int, error)
	GetStaleVLMFolders(promptVersion int, instructionsHash string) ([]string, error)
}

// EngineDeps is what the engine is built from.
type EngineDeps struct {
	// Work runs and reports what the engine does on its own.
	Work  *work.Host
	Store EngineStore
	Jobs  *jobs.List
	// Layout returns where models and runtimes are kept.
	Layout func() (paths.Layout, error)
	// Thumbs returns the thumbnail cache, or nil before there is one.
	Thumbs func() *cullImage.ThumbCache
	// AnalysisRunning reports whether an analysis may be using the engine.
	AnalysisRunning func() bool
}

// Engine owns CullSnap's own model for photo descriptions: which one is set up,
// the process that runs it and what is known to be wrong with it.
type Engine struct {
	work            *work.Host
	store           EngineStore
	jobs            *jobs.List
	layout          func() (paths.Layout, error)
	thumbs          func() *cullImage.ThumbCache
	analysisRunning func() bool

	// manager, events and profile are set at startup, before any work begins.
	manager *vlm.Manager
	events  chan vlm.ManagerEvent
	profile vlm.HardwareProfile

	setupMu sync.Mutex   // held while a model is installed or removed
	issue   atomic.Value // string: why the chosen model cannot be used
}

// NewEngine returns the engine. It has no model until Start or Use.
func NewEngine(d EngineDeps) *Engine {
	return &Engine{
		work: d.Work, store: d.Store, jobs: d.Jobs, layout: d.Layout,
		thumbs: d.Thumbs, analysisRunning: d.AnalysisRunning,
	}
}

// Start prepares the manager of the engine and restores the model chosen in an
// earlier session. A second call does nothing, as the window can be reloaded.
func (e *Engine) Start(runtimeDir string, keepRunning bool) {
	if e.manager != nil {
		return
	}
	// An engine that outlived a crash of CullSnap holds gigabytes of memory.
	if err := vlm.StopLeftoverEngines(runtimeDir); err != nil {
		logger.Log.Warn("analysis: failed to stop engines left over from an earlier session", "error", err)
	}
	events := make(chan vlm.ManagerEvent, 32)
	config := vlm.DefaultManagerConfig()
	config.KeepAlive = keepRunning
	e.Use(vlm.NewManager(config, events), vlm.ProbeHardware())
	e.forward(events)
	// Before the first request, so that it carries the person's instructions. Sanitized
	// again as a cheap defence against a tampered database.
	if raw, _ := e.store.GetConfig(vlm.ConfigKeyCustomInstructions); raw != "" {
		e.manager.SetCustomInstructions(vlm.SanitizeCustomInstructions(raw))
	}
	e.restore(runtimeDir)
	logger.Log.Debug("analysis: engine initialized", "tier", e.profile.Tier)
}

// Use sets the manager that runs the engine and the hardware it runs on.
func (e *Engine) Use(manager *vlm.Manager, profile vlm.HardwareProfile) {
	e.manager, e.profile = manager, profile
}

// forward tells the window what the manager reports, until Close closes events.
func (e *Engine) forward(events chan vlm.ManagerEvent) {
	e.events = events
	go func() {
		for event := range events {
			e.work.Emit("vlm:state-change", event)
		}
	}()
}

// Close stops the engine for good.
func (e *Engine) Close(ctx context.Context) {
	if e.manager != nil {
		if err := e.manager.Close(ctx); err != nil {
			logger.Log.Warn("analysis: failed to stop the engine", "error", err)
		}
	}
	if e.events != nil {
		close(e.events) // Close has sent the last event
	}
}

// Manager returns the manager that runs requests, or nil before there is one.
func (e *Engine) Manager() *vlm.Manager { return e.manager }

// Tier returns how capable the hardware is.
func (e *Engine) Tier() vlm.HardwareTier { return e.profile.Tier }

// Supported reports whether this computer can run the engine.
func (e *Engine) Supported() bool {
	return e.manager != nil && e.status(e.manager.Status()).Available
}

// Status returns the state of the engine.
func (e *Engine) Status() VLMStatus {
	if e.manager == nil {
		return VLMStatus{State: "unavailable"}
	}
	return e.status(e.manager.Status())
}

// DetailedStatus is Status with runtime figures.
func (e *Engine) DetailedStatus() VLMDetailedStatus {
	if e.manager == nil {
		return VLMDetailedStatus{VLMStatus: VLMStatus{State: "unavailable"}}
	}
	s := e.manager.Status()
	return VLMDetailedStatus{
		VLMStatus:    e.status(s),
		RestartCount: s.RestartCount,
		InferCount:   s.InferCount,
		RAMUsageMB:   s.RAMUsageMB,
	}
}

// StartEngine starts the engine now.
func (e *Engine) StartEngine(ctx context.Context) error {
	if e.manager == nil {
		return fmt.Errorf("VLM not initialized")
	}
	if err := e.manager.EnsureRunning(ctx); err != nil {
		e.NoteSetupIssue(err)
		if errors.Is(err, vlm.ErrSetupIncomplete) {
			return errVLMSetupNeeded // the details are in the log
		}
		return err
	}
	e.issue.Store("") // the files passed their check after all
	return nil
}

// StopEngine stops the engine.
func (e *Engine) StopEngine(ctx context.Context) error {
	if e.manager == nil {
		return nil
	}
	return e.manager.Stop(ctx)
}

// KeepRunning sets whether the engine stays loaded when it is idle, which starts
// the next analysis faster but holds gigabytes of memory.
func (e *Engine) KeepRunning(keep bool) {
	if e.manager == nil {
		return
	}
	e.manager.UpdateConfig(func(cfg *vlm.ManagerConfig) { cfg.KeepAlive = keep })
	logger.Log.Debug("analysis: engine idle setting applied", "keepRunning", keep)
}

// ForgetInstructions drops the person's instructions from the engine.
func (e *Engine) ForgetInstructions() {
	if e.manager != nil {
		e.manager.SetCustomInstructions("")
	}
}

// StaleStatus checks if any folders have outdated VLM scores against
// the current prompt version OR the current custom-instructions hash.
func (e *Engine) StaleStatus() VLMStaleStatus {
	currentHash := vlm.HashCustomInstructions(e.CustomInstructions())
	folders, err := e.store.GetStaleVLMFolders(describe.PromptVersion, currentHash)
	if err != nil {
		logger.Log.Warn("analysis: failed to check stale VLM folders", "error", err)
		return VLMStaleStatus{CurrentPrompt: describe.PromptVersion}
	}
	return VLMStaleStatus{
		Stale:         len(folders) > 0,
		StaleFolders:  folders,
		CurrentPrompt: describe.PromptVersion,
	}
}

// CustomInstructions returns the persisted custom instructions for the
// VLM system prompt. Empty string when none have been set.
func (e *Engine) CustomInstructions() string {
	v, _ := e.store.GetConfig(vlm.ConfigKeyCustomInstructions)
	return v
}

// SetCustomInstructions sanitizes the raw user input, persists it to the
// config KV, and pushes the cleaned value into the manager so subsequent
// inferences pick it up immediately. Returns the sanitized value so the UI can
// reflect any rejected/truncated content. The next analysis run will detect a
// hash mismatch on cached scores and re-score affected photos.
func (e *Engine) SetCustomInstructions(raw string) (string, error) {
	sanitized := vlm.SanitizeCustomInstructions(raw)
	earlier, err := e.store.GetConfig(vlm.ConfigKeyCustomInstructions)
	if err != nil {
		logger.Log.Warn("analysis: failed to read the earlier VLM custom instructions", "error", err)
	}
	if err := e.store.SetConfig(vlm.ConfigKeyCustomInstructions, sanitized); err != nil {
		logger.Log.Error("analysis: failed to persist VLM custom instructions", "error", err)
		return sanitized, fmt.Errorf("persist custom instructions: %w", err)
	}
	if err != nil || sanitized != earlier {
		e.RetryFailedDescriptions()
	}
	if e.manager != nil {
		e.manager.SetCustomInstructions(sanitized)
	}
	logger.Log.Info("analysis: VLM custom instructions updated",
		"length", len(sanitized),
		"truncated", len([]rune(raw)) > vlm.MaxCustomInstructionsLen,
	)
	return sanitized, nil
}

// StorageInfo returns disk usage for AI models, runtime, and scores DB.
func (e *Engine) StorageInfo() AIStorageInfo {
	layout, err := e.layout()
	if err != nil {
		return AIStorageInfo{}
	}
	cullsnapDir := layout.Runtime

	modelName, _ := e.store.GetConfig(vlm.ConfigKeyModelName)
	backend, _ := e.store.GetConfig(vlm.ConfigKeyBackend)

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

		PaidDescriptions: e.paidDescriptions(),
	}
}

// paidDescriptions is 0 when they can't be counted: the dialog that shows it
// has to open all the same.
func (e *Engine) paidDescriptions() int {
	paid, err := e.store.CountPaidDescriptions(LocalDescriptions())
	if err != nil {
		logger.Log.Warn("analysis: failed to count paid descriptions", "error", err)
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

// LocalDescriptions is what can be made again without paying.
func LocalDescriptions() storage.LocalDescriptions {
	return storage.LocalDescriptions{Backends: vlm.LocalBackends(), Models: vlm.LocalModelNames()}
}

// VLMStatus reports the VLM engine state to the frontend.
type VLMStatus struct {
	State        string `json:"state"`
	ModelName    string `json:"modelName"`
	Backend      string `json:"backend"`
	Uptime       string `json:"uptime"`
	Available    bool   `json:"available"`
	HardwareTier string `json:"hardwareTier"`
	SetupIssue   string `json:"setupIssue"` // why a chosen model cannot be used, or empty
}

// statusFromManager converts a vlm.ManagerStatus + hardware probe into a VLMStatus.
func statusFromManager(s vlm.ManagerStatus, tier vlm.HardwareTier) VLMStatus {
	return VLMStatus{
		State:        s.State,
		ModelName:    s.ModelName,
		Backend:      s.Backend,
		Uptime:       s.Uptime,
		Available:    tier != vlm.TierLegacy && vlm.EngineSupported(),
		HardwareTier: tier.String(),
	}
}

// VLMDetailedStatus extends VLMStatus with runtime stats for the engine status panel.
type VLMDetailedStatus struct {
	VLMStatus
	RestartCount int   `json:"restartCount"`
	InferCount   int   `json:"inferCount"`
	RAMUsageMB   int64 `json:"ramUsageMB"`
}

// AIStorageInfo reports disk usage for AI-related data.
type AIStorageInfo struct {
	ModelSizeMB    int64  `json:"modelSizeMB"`
	RuntimeSizeMB  int64  `json:"runtimeSizeMB"`
	ScoresDBSizeMB int64  `json:"scoresDBSizeMB"`
	TotalMB        int64  `json:"totalMB"`
	ModelName      string `json:"modelName"`
	RuntimeName    string `json:"runtimeName"`
	// PaidDescriptions is how many descriptions came from an AI provider.
	PaidDescriptions int `json:"paidDescriptions"`
}

// VLMStaleStatus reports whether VLM scores for a folder are outdated.
type VLMStaleStatus struct {
	Stale         bool     `json:"stale"`
	StaleFolders  []string `json:"staleFolders"`
	CurrentPrompt int      `json:"currentPrompt"`
}
