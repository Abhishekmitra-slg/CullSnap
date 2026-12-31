package app

import (
	"context"
	"cullsnap/internal/cloudsource"
	"cullsnap/internal/cloudsource/providers/googledrive"
	"cullsnap/internal/cloudsource/providers/icloud"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/device"
	"cullsnap/internal/export"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/paths"
	"cullsnap/internal/raw"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/updater"
	"cullsnap/internal/video"
	"cullsnap/internal/vlm"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	cullImage "cullsnap/internal/image"

	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sync/errgroup"
)

// Contributor represents a project contributor parsed from CONTRIBUTORS.yml.
type Contributor struct {
	Name   string `json:"name"`
	GitHub string `json:"github"`
	Role   string `json:"role"`
	Bio    string `json:"bio"`
	Avatar string `json:"avatar"`
}

// AboutInfo contains app metadata returned by GetAboutInfo.
type AboutInfo struct {
	Version       string        `json:"version"`
	GoVersion     string        `json:"goVersion"`
	WailsVersion  string        `json:"wailsVersion"`
	SQLiteVersion string        `json:"sqliteVersion"`
	FFmpegVersion string        `json:"ffmpegVersion"`
	License       string        `json:"license"`
	Repo          string        `json:"repo"`
	Contributors  []Contributor `json:"contributors"`
}

// App struct
type App struct {
	ctx                     context.Context // set by Startup, ends when Shutdown begins
	cancel                  context.CancelFunc
	ready                   chan struct{} // closed when Startup is over, see HoldUntilStarted
	startupErr              error         // set before ready closes
	work                    backgroundWork
	emitEvent               func(name string, data ...any) // sends to the window, nil in tests
	store                   *storage.SQLiteStore
	dedupeMutex             sync.Mutex
	dedupeCancel            context.CancelFunc
	dedupePlan              duplicatePlan // last scan result, guarded by dedupeMutex
	dedupeRunMu             sync.Mutex    // held while a scan, move or undo runs
	thumbCache              *cullImage.ThumbCache
	settings                settings
	importsMu               sync.Mutex // held during an import or a change of imports folder
	photoFiles              sync.Mutex // held while the files of shots are read or changed together
	ratingFiles             ratingFiles
	importsMove             importsMoveState
	deviceImport            deviceImportState
	preloadMu               sync.Mutex
	preloadCancel           context.CancelFunc // stops the thumbnails of the previous folder
	enrichMu                sync.Mutex
	enrichCancel            context.CancelFunc
	enrichPaths             []string // videos of the open folder, guarded by enrichMu
	scanMu                  sync.Mutex
	scanCancel              context.CancelFunc // stops the newest folder scan, guarded by scanMu
	MediaURL                string             // address of the media server with its secret, set from main
	OnAllowDir              func(dir string)   // called to register a directory with the media server allowlist
	Version                 string             // set from main.version (build-time ldflags)
	ContributorsRaw         string             // raw CONTRIBUTORS.yml content embedded at build time
	ChangelogRaw            string             // raw CHANGELOG.md content embedded at build time
	UpdatePublicKey         []byte             // ECDSA public key for update signature verification
	GoogleDriveClientID     string             // OAuth client ID (injected via ldflags or env var)
	GoogleDriveClientSecret string             // OAuth client secret (injected via ldflags or env var)
	Paths                   paths.Layout       // data folders, set from main; read through layout()
	updater                 *updater.Updater   // manages self-update checks
	cloudRegistry           *cloudsource.Registry
	mirrorManager           *cloudsource.MirrorManager
	tokenStore              *cloudsource.TokenStore
	mirrorCancels           map[string]context.CancelFunc
	mirrorMu                sync.Mutex
	deviceDetector          device.Detector
	registry                *scoring.Registry
	pipeline                *scoring.Pipeline
	analysisMu              sync.Mutex
	analysisCancel          context.CancelFunc
	vlmManager              *vlm.Manager
	vlmEvents               chan vlm.ManagerEvent
	vlmHWProfile            vlm.HardwareProfile // cached at startup, hardware doesn't change
	vlmSetupMu              sync.Mutex          // held while a model is installed or removed
	vlmIssue                atomic.Value        // string: why the chosen model cannot be used
	analysesRunning         atomic.Int32        // includes cancelled runs that are still winding down
	jobs                    jobs.List           // background work, as the window shows it
}

// NewApp creates a new App application struct
func NewApp(store *storage.SQLiteStore) *App {
	return &App{store: store}
}

// HoldUntilStarted makes methods that need Startup wait for it. Call it before the window
// opens, since the window can call methods while Startup still runs. It is not a method,
// because Wails lets the window call every exported one, and a late call would make all
// methods wait forever.
func HoldUntilStarted(a *App) {
	a.ready = make(chan struct{})
}

// layout returns the data folders that main set. An App built without them, as in
// tests, gets the default ones.
func (a *App) layout() (paths.Layout, error) {
	if a.Paths != (paths.Layout{}) {
		return a.Paths, nil
	}
	l, err := paths.Resolve()
	if err != nil {
		logger.Log.Error("app: failed to resolve data folders", "error", err)
		return paths.Layout{}, fmt.Errorf("resolve data folders: %w", err)
	}
	return l, nil
}

// Startup is called when the app starts. Methods that the window calls meanwhile wait
// for it. If it panics, they return an error instead of ending the app.
func (a *App) Startup(ctx context.Context) {
	a.emitEvent = func(name string, data ...any) { wailsRuntime.EventsEmit(ctx, name, data...) }
	// Wails never cancels its context, so background work would not notice the end.
	a.ctx, a.cancel = context.WithCancel(ctx)
	watchJobs(a)

	err := safely.Do("startup", func() error {
		a.startup()
		return nil
	})
	if err != nil {
		a.startupErr = errStartupFailed
	}
	if a.ready != nil {
		close(a.ready)
	}
	// The window can load before this point.
	a.emit("app-ready")
}

func (a *App) startup() {
	// Log startup diagnostics: time since last run, quick-restart warning, dev build detection.
	logStartupContext(a.store, a.Version)

	// Repair bundle signature if the auto-updater replaced the binary
	// without re-signing. Must run before any TCC-gated operations.
	ensureBundleSigned()

	layout, _ := a.layout() // logged there; main has already set it
	cfg := a.loadOrInitConfig(video.FFmpegPath())
	a.settings.current.Store(cfg)

	tc, err := cullImage.NewThumbCache(cfg.CacheDir, cfg.UseNativeSips)
	if err != nil {
		logger.Log.Error("Failed to initialize thumbnail cache", "error", err)
	} else {
		a.thumbCache = tc
	}

	// Move the photos of earlier versions out of the cache. It needs the config,
	// and has to be done before the window shows folders.
	a.moveImportsAtStartup(a.ctx)

	// An App without folders from main, as in tests, must not delete real files.
	if a.Paths != (paths.Layout{}) {
		a.runInBackground("old preview cleanup", func(ctx context.Context) {
			if err := raw.RemoveEarlierPreviews(ctx, a.Paths.EarlierPreviews(), a.Paths.Previews()); err != nil {
				logger.Log.Warn("Failed to remove old RAW previews", "error", err)
			}
		}, nil)
	}

	// Start background goroutine to push system metrics every second
	a.runInBackground("system metrics", a.emitSystemMetrics, nil)

	// The download can take minutes, and photos work without it.
	if !video.Ready() {
		a.runInBackground("FFmpeg download", func(ctx context.Context) { a.installFFmpeg(ctx, layout.Runtime) }, nil)
	}

	// Start auto-update checker
	a.updater = updater.NewUpdater(a.ctx, a.Version, a.UpdatePublicKey, cfg.AutoUpdate)
	a.updater.Start()

	// Initialize cloud source infrastructure
	cloudDir := filepath.Join(cfg.CacheDir, "cloud")
	a.tokenStore = cloudsource.NewTokenStore(a.tokenDir(cloudDir))
	a.cloudRegistry = cloudsource.NewRegistry()
	a.mirrorManager = cloudsource.NewMirrorManager(cloudDir, a.store, cfg.MaxCloudCacheMB, cfg.ThumbnailWorkers)
	a.mirrorCancels = make(map[string]context.CancelFunc)
	logger.Log.Info("Cloud source infrastructure initialized", "cloudDir", cloudDir)

	// Register Google Drive provider (credentials from ldflags or env vars)
	gdProvider := googledrive.New(a.tokenStore, a.GoogleDriveClientID, a.GoogleDriveClientSecret)
	a.cloudRegistry.Register(gdProvider)
	if a.GoogleDriveClientID != "" {
		logger.Log.Info("Cloud provider registered", "provider", gdProvider.ID())
	} else {
		logger.Log.Warn("Google Drive credentials not configured — cloud feature disabled")
	}

	// Register iCloud Photos provider (macOS only; stub on other platforms)
	icloudProvider := icloud.New(a.tokenStore)
	a.cloudRegistry.Register(icloudProvider)
	logger.Log.Info("Cloud provider registered", "provider", icloudProvider.ID())

	// Initialize device detector (all platforms — stub on non-macOS)
	a.deviceDetector = device.NewDetector()
	a.deviceDetector.OnConnect(func(d device.Device) {
		a.emit("device-connected", d)
		logger.Log.Info("device: connected event emitted", "name", d.Name, "serial", d.Serial)
	})
	a.deviceDetector.OnDisconnect(func(d device.Device) {
		a.emit("device-disconnected", d)
		logger.Log.Info("device: disconnected event emitted", "name", d.Name, "serial", d.Serial)
	})
	a.runInBackground("device detector", a.deviceDetector.Start, nil)
	logger.Log.Info("Device detector started")

	// Initialize AI plugin registry (guard against double Startup from Wails WebView reload).
	if a.registry == nil {
		a.registry = scoring.NewRegistry()
		a.pipeline = scoring.NewPipeline(a.registry)

		cullsnapDir := layout.Runtime

		if detector, err := scoring.NewFaceDetectorPlugin(cullsnapDir); err == nil {
			a.registry.Register(detector)
		}
		if embedder, err := scoring.NewFaceEmbedderPlugin(cullsnapDir); err == nil {
			a.registry.Register(embedder)
		}
		a.registry.Register(&scoring.SharpnessPlugin{})

		// Try init with existing runtime.
		if libPath, err := scoring.InstalledONNXRuntime(cullsnapDir); err != nil {
			logger.Log.Info("app: ONNX Runtime not loaded", "reason", err)
		} else if initErr := a.registry.InitAll(libPath); initErr != nil {
			logger.Log.Warn("app: AI models not loaded", "error", initErr)
		}
		a.loadAIWeights()
	}

	// Initialize VLM manager (guard against double Startup from Wails WebView reload).
	if a.vlmManager == nil {
		// An engine that outlived a crash of CullSnap holds gigabytes of memory.
		if err := vlm.StopLeftoverEngines(layout.Runtime); err != nil {
			logger.Log.Warn("app: failed to stop engines left over from an earlier session", "error", err)
		}
		a.vlmHWProfile = vlm.ProbeHardware()
		a.vlmEvents = make(chan vlm.ManagerEvent, 32)
		managerConfig := vlm.DefaultManagerConfig()
		managerConfig.KeepAlive = a.config().KeepAIEngineRunning
		a.vlmManager = vlm.NewManager(managerConfig, a.vlmEvents)
		go a.forwardVLMEvents(a.vlmEvents) // ends when Shutdown closes the channel
		// Hydrate the manager's custom-instructions cache so the very first
		// inference call after launch already carries the user's prompt suffix.
		// Re-sanitize on load — the value on disk was sanitized when written, but
		// running it through sanitize() again is a cheap defence against a tampered DB.
		if raw, _ := a.store.GetConfig(vlm.ConfigKeyCustomInstructions); raw != "" {
			a.vlmManager.SetCustomInstructions(vlm.SanitizeCustomInstructions(raw))
		}
		a.restoreVLMModel(layout.Runtime)
		logger.Log.Debug("app: VLM manager initialized", "tier", a.vlmHWProfile.Tier)
	}

	logger.Log.Info("app: AI scoring state loaded", "enabled", cfg.AIScoringEnabled, "registryAvailable", a.registry.Available())

	// Comparing the copied files takes too long to wait for.
	a.runInBackground("import clean-up", a.clearImportSources, nil)
}

// Shutdown stops all background work and waits for it, so that nothing uses the
// database after the caller closes it. It gives up after shutdownTimeout.
func (a *App) Shutdown() {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	a.work.close()
	if a.ready != nil {
		select {
		case <-a.ready:
		case <-ctx.Done():
			logger.Log.Warn("app: closing although startup has not finished")
			return
		}
	}
	if a.cancel != nil {
		a.cancel()
	}

	// Before waiting, because work may be waiting for an answer of the engine.
	if a.vlmManager != nil {
		if err := a.vlmManager.Close(ctx); err != nil {
			logger.Log.Warn("app: failed to stop the VLM engine", "error", err)
		}
	}
	if a.vlmEvents != nil {
		close(a.vlmEvents) // Close has sent the last event
	}
	if a.updater != nil && !a.updater.Wait(ctx) {
		logger.Log.Warn("app: update check did not stop in time")
	}
	if !a.work.wait(ctx) {
		logger.Log.Warn("app: background work did not stop in time")
	}
	logger.Log.Debug("app: shutdown complete", "duration", time.Since(start))
}

func (a *App) loadOrInitConfig(ffmpegPath string) *AppConfig {
	maxConn, _ := a.store.GetConfig("maxConnections")
	importsDir, _ := a.store.GetConfig(importsDirKey)
	if maxConn == "" {
		probe := RunSystemProbe(ffmpegPath)
		layout, _ := a.layout() // logged there
		cfg := DeriveDefaults(probe, layout)
		cfg.ImportsDir = importsDir
		if err := a.persistConfig(&cfg); err != nil {
			logger.Log.Warn("app: failed to save the default settings", "error", err)
		}
		return &cfg
	}

	cfg := &AppConfig{ImportsDir: importsDir}
	cfg.MaxConnections, _ = strconv.Atoi(maxConn)
	val, _ := a.store.GetConfig("thumbnailWorkers")
	cfg.ThumbnailWorkers, _ = strconv.Atoi(val)
	val, _ = a.store.GetConfig("scannerWorkers")
	cfg.ScannerWorkers, _ = strconv.Atoi(val)
	val, _ = a.store.GetConfig("serverIdleTimeoutSec")
	cfg.ServerIdleTimeoutSec, _ = strconv.Atoi(val)
	cfg.CacheDir, _ = a.store.GetConfig("cacheDir")
	cfg.AutoUpdate, _ = a.store.GetConfig("autoUpdate")
	useNativeSipsVal, _ := a.store.GetConfig("useNativeSips")
	if useNativeSipsVal == "false" {
		cfg.UseNativeSips = false
	} else {
		// Default: true on darwin, false elsewhere
		cfg.UseNativeSips = stdruntime.GOOS == "darwin"
	}
	val, _ = a.store.GetConfig("maxCloudCacheMB")
	cfg.MaxCloudCacheMB, _ = strconv.Atoi(val)

	aiEnabledVal, _ := a.store.GetConfig("ai_scoring_enabled")
	cfg.AIScoringEnabled = aiEnabledVal == "true"
	cfg.AIProvider, _ = a.store.GetConfig("ai_provider")
	keepEngine, _ := a.store.GetConfig(vlm.ConfigKeyKeepAlive)
	cfg.KeepAIEngineRunning = keepEngine == "true"
	ratingsInXMP, _ := a.store.GetConfig(ratingsInXMPKey)
	cfg.RatingsInXMP = ratingsInXMP == "true"

	// Always re-run the probe on startup so hardware info stays current.
	cfg.Probe = RunSystemProbe(ffmpegPath)

	layout, _ := a.layout() // logged there
	cfg.keepUsable(layout)
	return cfg
}

// persistConfig saves every setting. It goes on after a failure, so that one value that
// cannot be saved does not cost the others.
func (a *App) persistConfig(cfg *AppConfig) error {
	values := []struct{ key, value string }{
		{"maxConnections", strconv.Itoa(cfg.MaxConnections)},
		{"thumbnailWorkers", strconv.Itoa(cfg.ThumbnailWorkers)},
		{"scannerWorkers", strconv.Itoa(cfg.ScannerWorkers)},
		{"serverIdleTimeoutSec", strconv.Itoa(cfg.ServerIdleTimeoutSec)},
		{"cacheDir", cfg.CacheDir},
		{"autoUpdate", cfg.AutoUpdate},
		{"useNativeSips", strconv.FormatBool(cfg.UseNativeSips)},
		{"maxCloudCacheMB", strconv.Itoa(cfg.MaxCloudCacheMB)},
		{"ai_scoring_enabled", strconv.FormatBool(cfg.AIScoringEnabled)},
		{"ai_provider", cfg.AIProvider},
		{importsDirKey, cfg.ImportsDir},
		{vlm.ConfigKeyKeepAlive, strconv.FormatBool(cfg.KeepAIEngineRunning)},
		{ratingsInXMPKey, strconv.FormatBool(cfg.RatingsInXMP)},
	}
	var errs []error
	if probeJSON, err := json.Marshal(cfg.Probe); err != nil {
		errs = append(errs, fmt.Errorf("failed to encode probe: %w", err))
	} else {
		values = append(values, struct{ key, value string }{"probe", string(probeJSON)})
	}
	for _, setting := range values {
		if err := a.store.SetConfig(setting.key, setting.value); err != nil {
			errs = append(errs, fmt.Errorf("failed to save %s: %w", setting.key, err))
		}
	}
	return errors.Join(errs...)
}

// GetAppConfig returns the current configuration including last system probe data.
func (a *App) GetAppConfig() (*AppConfig, error) {
	if err := a.waitReady(); err != nil {
		return nil, err
	}
	if a.settings.current.Load() == nil {
		return nil, fmt.Errorf("config not initialised")
	}
	cfg := *a.config()
	return &cfg, nil
}

// SaveAppConfig persists user-overridden values.
func (a *App) SaveAppConfig(cfg AppConfig) error {
	if err := a.waitReady(); err != nil {
		return err
	}
	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()

	layout, err := a.layout()
	if err != nil {
		return err
	}
	cfg.Probe = a.config().Probe
	// Only ChooseImportsFolder and UseDefaultImportsFolder change it. The window
	// saves its own copy of the config, which may be out of date.
	cfg.ImportsDir = a.config().ImportsDir
	cfg.keepUsable(layout)
	if err := a.persistConfig(&cfg); err != nil {
		logger.Log.Error("app: failed to save settings", "error", err)
		return fmt.Errorf("failed to save settings: %w", err)
	}
	a.settings.current.Store(&cfg)
	a.keepEngineRunning(cfg.KeepAIEngineRunning)

	// Propagate cache limit change to the live CacheManager
	if a.mirrorManager != nil && a.mirrorManager.Cache != nil {
		a.mirrorManager.Cache.SetMaxCacheMB(cfg.MaxCloudCacheMB)
	}
	logger.Log.Info("app: config saved", "aiEnabled", cfg.AIScoringEnabled, "aiProvider", cfg.AIProvider)
	return nil
}

// keepEngineRunning sets whether the engine that describes photos stays loaded when it
// is idle, which starts the next analysis faster but holds gigabytes of memory.
func (a *App) keepEngineRunning(keep bool) {
	if a.vlmManager == nil {
		return
	}
	a.vlmManager.UpdateConfig(func(cfg *vlm.ManagerConfig) { cfg.KeepAlive = keep })
	logger.Log.Debug("app: engine idle setting applied", "keepRunning", keep)
}

// GetAboutInfo returns app metadata, tech stack versions, and contributors.
func (a *App) GetAboutInfo() *AboutInfo {
	info := &AboutInfo{
		Version:       a.Version,
		GoVersion:     stdruntime.Version(),
		WailsVersion:  "v2.11.0",
		SQLiteVersion: a.getSQLiteVersion(),
		FFmpegVersion: video.GetFFmpegVersion(),
		License:       "AGPL-3.0",
		Repo:          "https://github.com/Abhishekmitra-slg/CullSnap",
		Contributors:  parseContributors(a.ContributorsRaw),
	}
	return info
}

func (a *App) getSQLiteVersion() string {
	ver, err := a.store.GetSQLiteVersion()
	if err != nil {
		return "unknown"
	}
	return ver
}

// parseContributors parses the simple YAML list format from CONTRIBUTORS.yml.
func parseContributors(raw string) []Contributor {
	var contributors []Contributor
	var current *Contributor

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "---" {
			continue
		}
		if strings.HasPrefix(trimmed, "- name:") {
			if current != nil {
				current.Avatar = fmt.Sprintf("https://github.com/%s.png", current.GitHub)
				contributors = append(contributors, *current)
			}
			current = &Contributor{Name: strings.TrimSpace(strings.TrimPrefix(trimmed, "- name:"))}
		} else if current != nil {
			switch {
			case strings.HasPrefix(trimmed, "github:"):
				current.GitHub = strings.TrimSpace(strings.TrimPrefix(trimmed, "github:"))
			case strings.HasPrefix(trimmed, "role:"):
				current.Role = strings.TrimSpace(strings.TrimPrefix(trimmed, "role:"))
			case strings.HasPrefix(trimmed, "bio:"):
				current.Bio = strings.TrimSpace(strings.TrimPrefix(trimmed, "bio:"))
			}
		}
	}
	if current != nil {
		current.Avatar = fmt.Sprintf("https://github.com/%s.png", current.GitHub)
		contributors = append(contributors, *current)
	}
	return contributors
}

// ResetAppConfig re-runs the system probe and resets config to derived defaults.
func (a *App) ResetAppConfig() (*AppConfig, error) {
	if err := a.waitReady(); err != nil {
		return nil, err
	}
	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()

	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	cfg := DeriveDefaults(RunSystemProbe(video.FFmpegPath()), layout)
	// A reset must not send new imports somewhere else.
	cfg.ImportsDir = a.config().ImportsDir
	if err := a.store.DeleteAllConfig(); err != nil {
		return nil, fmt.Errorf("failed to delete the settings: %w", err)
	}
	if err := a.persistConfig(&cfg); err != nil {
		return nil, fmt.Errorf("failed to save the default settings: %w", err)
	}
	a.settings.current.Store(&cfg)
	a.keepEngineRunning(cfg.KeepAIEngineRunning)
	result := cfg
	return &result, nil
}

// CheckForUpdate triggers an immediate update check.
func (a *App) CheckForUpdate() error {
	if err := a.waitReady(); err != nil {
		return err
	}
	if a.updater == nil {
		return fmt.Errorf("updater not initialized")
	}
	return a.updater.CheckNow()
}

// DownloadUpdate downloads the pending update.
func (a *App) DownloadUpdate() error {
	if err := a.waitReady(); err != nil {
		return err
	}
	if a.updater == nil {
		return fmt.Errorf("updater not initialized")
	}
	return a.updater.DownloadUpdate()
}

// RestartForUpdate applies the downloaded update and restarts the app.
func (a *App) RestartForUpdate() error {
	if err := a.waitReady(); err != nil {
		return err
	}
	if a.updater == nil {
		return fmt.Errorf("updater not initialized")
	}
	return a.updater.RestartForUpdate()
}

// SelectDirectory opens a native OS dialog to select a folder
func (a *App) SelectDirectory() (string, error) {
	if err := a.waitReady(); err != nil {
		return "", err
	}
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Folder to Cull",
	})
	if err != nil {
		return "", err
	}
	if dir != "" {
		_ = a.store.AddRecent(dir)
		if a.OnAllowDir != nil {
			a.OnAllowDir(dir)
		}
	}
	return dir, nil
}

// SelectExportDirectory opens a native OS dialog to select an export folder
func (a *App) SelectExportDirectory() (string, error) {
	if err := a.waitReady(); err != nil {
		return "", err
	}
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Export Destination",
	})
	return dir, err
}

// installFFmpeg downloads the video tools. Then it reads the lengths of the videos in the
// open folder and tells the window, which asks for the missing thumbnails again.
func (a *App) installFFmpeg(ctx context.Context, cullsnapDir string) {
	var installErr error
	job := a.jobs.Start(jobFFmpeg, "", unitBytes, nil)
	defer job.Finish(ctx, &installErr)
	start := time.Now()
	if err := video.Install(ctx, cullsnapDir); err != nil {
		logger.Log.Error("app: FFmpeg is not available, so videos have no thumbnail or length", "error", err)
	}
	if video.FFmpegPath() == "" {
		installErr = userError("FFmpeg could not be downloaded, so videos have no thumbnail or length.")
		a.emit("ffmpeg-failed")
		return
	}
	logger.Log.Info("app: FFmpeg installed", "duration", time.Since(start))
	job.End(nil) // what follows is about the open folder, not the download

	a.settings.mu.Lock()
	cfg := *a.config()
	cfg.Probe.FFmpegReady = true
	a.settings.current.Store(&cfg)
	a.settings.mu.Unlock()

	a.emit("ffmpeg-ready") // first, because the window then starts to listen for the lengths

	a.enrichMu.Lock()
	videoPaths := a.enrichPaths
	a.enrichMu.Unlock()
	if len(videoPaths) > 0 {
		a.startEnrichment(videoPaths)
	}
}

// startEnrichment cancels any running enrichment, then starts a new one.
// Safe to call multiple times (e.g. when user switches folders).
func (a *App) startEnrichment(videoPaths []string) {
	a.enrichMu.Lock()
	if a.enrichCancel != nil {
		a.enrichCancel()
	}
	ctx, cancel := context.WithCancel(a.appContext())
	a.enrichCancel = cancel
	a.enrichPaths = videoPaths
	a.enrichMu.Unlock()

	a.runInBackground("video durations", func(context.Context) {
		defer cancel()
		a.enrichVideoDurations(ctx, videoPaths)
	}, nil)
}

// enrichVideoDurations runs a worker pool of cfg.ScannerWorkers goroutines.
// Each worker calls ffprobe on one video at a time.
// Results are pushed to the frontend via "video-duration-ready" events.
// Emits "video-duration-complete" when all workers finish.
func (a *App) enrichVideoDurations(ctx context.Context, videoPaths []string) {
	if len(videoPaths) == 0 {
		a.emit("video-duration-complete")
		return
	}

	work := make(chan string, len(videoPaths))
	for _, p := range videoPaths {
		work <- p
	}
	close(work)

	var wg sync.WaitGroup
	for range a.config().ScannerWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range work {
				select {
				case <-ctx.Done():
					return
				default:
				}
				var dur float64
				err := safely.Do("video duration", func() (err error) {
					dur, err = video.GetDuration(path)
					return err
				})
				if err != nil {
					logger.Log.Warn("Duration enrichment failed", "file", filepath.Base(path), "error", err)
					continue
				}
				a.emit("video-duration-ready", map[string]interface{}{
					"path":     path,
					"duration": dur,
				})
			}
		}()
	}

	wg.Wait()
	// The interface stops listening on this event, so a cancelled run must stay
	// quiet or it would cut off the run that replaced it.
	if ctx.Err() != nil {
		return
	}
	a.emit("video-duration-complete")
}

// GetSelections returns map of selections for a session
func (a *App) GetSelections(sessionID string) (map[string]bool, error) {
	return a.store.GetSelections(sessionID)
}

// ToggleSelection sets the selection status of a photo
func (a *App) ToggleSelection(path string, sessionID string, selected bool) error {
	return a.store.SaveSelection(path, sessionID, selected)
}

// GetExportedStatus returns map of exported paths under a directory
func (a *App) GetExportedStatus(dirPath string) (map[string]bool, error) {
	return a.store.GetExportedInDirectory(dirPath)
}

// stopPreload cancels the thumbnails of the folder that was open before. They would
// compete with the current folder for the disk, the processor and memory. The call that
// made them then returns with the thumbnails finished so far.
func (a *App) stopPreload() {
	a.replacePreload(nil)
}

func (a *App) replacePreload(cancel context.CancelFunc) {
	a.preloadMu.Lock()
	defer a.preloadMu.Unlock()
	if a.preloadCancel != nil {
		a.preloadCancel()
	}
	a.preloadCancel = cancel
}

// PreloadThumbnails generates cached thumbnails for all images in a directory.
// Uses parallel goroutines (cfg.ThumbnailWorkers) for fast generation.
// Emits "thumb-progress" events for the UI loading animation.
// Returns photos with ThumbnailPath populated.
func (a *App) PreloadThumbnails(dirPath string) (photos []model.Photo, err error) {
	ctx, end, err := a.begin("thumbnails")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.replacePreload(cancel)
	job := a.jobs.Start(jobThumbnails, dirPath, unitPhotos, nil)
	defer job.Finish(ctx, &err)

	logger.Log.Info("PreloadThumbnails starting", "path", dirPath)
	if a.thumbCache == nil {
		// No cache available — return photos without thumbnail paths
		return scanner.ScanDirectory(dirPath)
	}

	photos, err = scanner.ScanDirectory(dirPath)
	if err != nil {
		return nil, err
	}

	// Build item list with mod times
	items := make([]struct {
		Path    string
		ModTime time.Time
	}, len(photos))

	for i := range photos {
		items[i] = struct {
			Path    string
			ModTime time.Time
		}{Path: photos[i].Path, ModTime: photos[i].TakenAt}
	}

	// Parallel thumbnail generation with progress — use config value
	numWorkers := a.config().ThumbnailWorkers

	// Count HEIC files in the batch so the UI can show decoder info
	heicCount := 0
	for _, item := range items {
		ext := strings.ToLower(filepath.Ext(item.Path))
		if ext == ".heic" || ext == ".heif" {
			heicCount++
		}
	}
	heicDecoder := ""
	if heicCount > 0 {
		if a.config().UseNativeSips && stdruntime.GOOS == "darwin" {
			heicDecoder = "sips"
		} else {
			heicDecoder = "ffmpeg"
		}
		logger.Log.Debug("HEIC files in batch", "heicCount", heicCount, "decoder", heicDecoder)
	}

	thumbnailMap := a.thumbCache.GenerateBatch(ctx, items, numWorkers, func(completed, total int) {
		payload := map[string]interface{}{
			"current": completed,
			"total":   total,
		}
		if heicCount > 0 {
			payload["heicCount"] = heicCount
			payload["heicDecoder"] = heicDecoder
		}
		job.Progress(int64(completed), int64(total), "")
		a.emit("thumb-progress", payload)
	})

	a.limitPictureCopies()

	// Populate ThumbnailPath on photos
	for i := range photos {
		if tp, ok := thumbnailMap[photos[i].Path]; ok {
			photos[i].ThumbnailPath = tp
		}
	}

	var videoPaths []string
	for i := range photos {
		if photos[i].IsVideo {
			videoPaths = append(videoPaths, photos[i].Path)
		}
	}
	if len(videoPaths) > 0 {
		a.startEnrichment(videoPaths)
	}
	return photos, nil
}

// limitPictureCopies removes old prepared pictures once a folder has loaded, if they
// take up more disk space than they may.
func (a *App) limitPictureCopies() {
	dir := a.thumbCache.CacheDir()
	a.runInBackground("limiting picture copies", func(ctx context.Context) {
		if err := cullImage.TrimSizes(ctx, dir); err != nil {
			logger.Log.Warn("app: failed to limit the disk space of pictures", "error", err)
		}
	}, nil)
}

// PreloadThumbnailsForPhotos generates thumbnails for pre-scanned photos.
// Unlike PreloadThumbnails, this does NOT re-scan the directory or re-enrich video durations.
// The caller is expected to pass photos already obtained from ScanDirectory.
func (a *App) PreloadThumbnailsForPhotos(photos []model.Photo) (_ []model.Photo, err error) {
	ctx, end, err := a.begin("thumbnails")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.replacePreload(cancel)
	job := a.jobs.Start(jobThumbnails, photosDir(photos), unitPhotos, nil)
	defer job.Finish(ctx, &err)

	logger.Log.Info("PreloadThumbnailsForPhotos starting", "count", len(photos))
	if a.thumbCache == nil {
		return photos, nil
	}

	if len(photos) == 0 {
		return photos, nil
	}

	prepItems := buildThumbnailItems(photos)
	useNativeSips := a.config().UseNativeSips
	heicCount, heicDecoder := detectHEICInfo(prepItems, useNativeSips)
	if heicCount > 0 {
		logger.Log.Debug("HEIC files in batch", "heicCount", heicCount, "decoder", heicDecoder)
	}

	// Convert to GenerateBatch's expected type
	items := make([]struct {
		Path    string
		ModTime time.Time
	}, len(prepItems))
	for i, item := range prepItems {
		items[i] = struct {
			Path    string
			ModTime time.Time
		}{Path: item.Path, ModTime: item.ModTime}
	}

	numWorkers := a.config().ThumbnailWorkers

	thumbnailMap := a.thumbCache.GenerateBatch(ctx, items, numWorkers, func(completed, total int) {
		payload := map[string]interface{}{
			"current": completed,
			"total":   total,
		}
		if heicCount > 0 {
			payload["heicCount"] = heicCount
			payload["heicDecoder"] = heicDecoder
		}
		job.Progress(int64(completed), int64(total), "")
		a.emit("thumb-progress", payload)
	})

	applyThumbnailPaths(photos, thumbnailMap)
	a.limitPictureCopies()

	// NO startEnrichment here — already done by ScanDirectory
	return photos, nil
}

// ExportPhotos copies specified photos/videos to a destination directory inside a specific subfolder,
// each with its .xmp files and Live Photo video.
// Files that fail are listed in the result and keep their selection so they can be retried.
// An error is returned only when the export could not run at all.
func (a *App) ExportPhotos(photos []model.Photo, destDir string, folderName string) (result model.ExportResult, err error) {
	ctx, end, err := a.begin("export")
	if err != nil {
		return model.ExportResult{}, err
	}
	defer end(&err)
	if folderName == "" {
		timestamp := time.Now().Format("20060102_150405")
		folderName = fmt.Sprintf("Session_%s", timestamp)
	}
	sessionDir := filepath.Join(destDir, folderName)

	job := a.jobs.Start(jobExport, photosDir(photos), unitPhotos, nil)
	defer job.Finish(ctx, &err)
	job.Progress(0, int64(len(photos)), "")

	// So that no edit file or move changes a shot halfway through its copy.
	a.photoFiles.Lock()
	defer a.photoFiles.Unlock()
	a.writeWaitingRatings()
	result, exportErr := export.Shots(ctx, photos, sessionDir, export.DefaultOptions())
	job.Progress(int64(len(result.Exported)), int64(len(photos)), "")
	if len(result.Failures) > 0 {
		reportFailures(ctx, job, len(result.Exported), countedPhotos(len(result.Failures))+" could not be exported.")
	}
	if exportErr != nil {
		logger.Log.Error("export: did not finish", "dest", sessionDir, "exported", len(result.Exported), "error", exportErr)
	}

	// Also for an export that was cut short by quitting: these files are already on
	// disk.
	markExported(a.store, result.Exported)
	return result, exportErr
}

// markExported records that photos arrived in an export, which also ends their pick.
// A bookkeeping error is logged rather than reported as a failed export, because the
// files are there.
func markExported(store *storage.SQLiteStore, paths []string) {
	for _, path := range paths {
		if err := store.MarkExported(path); err != nil {
			logger.Log.Warn("export: failed to mark file exported", "path", path, "error", err)
		}
		if err := store.SaveSelection(path, filepath.Dir(path), false); err != nil {
			logger.Log.Warn("export: failed to clear selection", "path", path, "error", err)
		}
	}
}

// GetRecentFolders returns previously accessed folders
func (a *App) GetRecentFolders() ([]string, error) {
	return a.store.GetRecents()
}

// OpenLog opens the log file
func (a *App) OpenLog() {
	layout, err := a.layout()
	if err != nil {
		return
	}
	logPath := layout.Log()
	// Fallback to exec.Command as BrowserOpenURL can struggle with file:// on mac
	switch stdruntime.GOOS {
	case "darwin":
		_ = exec.Command("open", logPath).Start()
	case "windows":
		_ = exec.Command("explorer", logPath).Start()
	default:
		_ = exec.Command("xdg-open", logPath).Start()
	}
}

// OpenFolderInFinder opens a folder in the native file manager
func (a *App) OpenFolderInFinder(path string) {
	switch stdruntime.GOOS {
	case "darwin":
		_ = exec.Command("open", path).Start()
	case "windows":
		_ = exec.Command("explorer", path).Start()
	default:
		_ = exec.Command("xdg-open", path).Start()
	}
}

// SystemResources represents the current system resource usage
type SystemResources struct {
	CPU       float64 `json:"cpu"`
	RAM       float64 `json:"ram"`
	DiskRead  float64 `json:"diskRead"`
	DiskWrite float64 `json:"diskWrite"`
	NetSent   float64 `json:"netSent"`
	NetRecv   float64 `json:"netRecv"`
}

// emitSystemMetrics runs in a background goroutine, pushing metrics to the
// frontend via Wails events every second. Stops when the app context is cancelled.
func (a *App) emitSystemMetrics(ctx context.Context) {
	var (
		lastDiskRead  uint64
		lastDiskWrite uint64
		lastNetSent   uint64
		lastNetRecv   uint64
		lastUpdate    time.Time
		proc          *process.Process
	)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		var metrics SystemResources

		if proc == nil {
			p, err := process.NewProcess(int32(os.Getpid()))
			if err == nil {
				proc = p
			}
		}

		if proc != nil {
			cpuPercent, _ := proc.CPUPercent()
			metrics.CPU = cpuPercent

			ioCounters, _ := proc.IOCounters()
			if ioCounters != nil {
				now := time.Now()
				if !lastUpdate.IsZero() {
					elapsed := now.Sub(lastUpdate).Seconds()
					if elapsed > 0 {
						metrics.DiskRead = float64(ioCounters.ReadBytes-lastDiskRead) / 1024 / 1024 / elapsed
						metrics.DiskWrite = float64(ioCounters.WriteBytes-lastDiskWrite) / 1024 / 1024 / elapsed
					}
				}
				lastDiskRead = ioCounters.ReadBytes
				lastDiskWrite = ioCounters.WriteBytes
				lastUpdate = now
			}
		}

		var m stdruntime.MemStats
		stdruntime.ReadMemStats(&m)
		metrics.RAM = float64(m.Alloc) / 1024 / 1024

		netStats, _ := net.IOCounters(false)
		if len(netStats) > 0 {
			stat := netStats[0]
			if lastNetSent > 0 && lastNetRecv > 0 {
				metrics.NetSent = float64(stat.BytesSent-lastNetSent) / 1024
				metrics.NetRecv = float64(stat.BytesRecv-lastNetRecv) / 1024
			}
			lastNetSent = stat.BytesSent
			lastNetRecv = stat.BytesRecv
		}

		a.emit("sys-metrics", metrics)
	}
}

// DedupeResult is the payload for the frontend. It describes proposed moves:
// no file has moved yet.
type DedupeResult struct {
	UniquePhotos    []model.Photo    `json:"uniquePhotos"`
	DuplicateGroups []DuplicateGroup `json:"duplicateGroups"`
	NotCompared     int              `json:"notCompared"` // photos that could not be read
}

// DuplicateGroup is the photo that stays in place and the ones proposed for moving.
type DuplicateGroup struct {
	Keep       DuplicateShot   `json:"keep"`
	Duplicates []DuplicateShot `json:"duplicates"`
}

// DuplicateShot is one photo with all its files: one file, or a JPEG followed by
// the RAW that the camera wrote with it, plus its sidecars. They stay or move together.
type DuplicateShot struct {
	Files    []model.Photo `json:"files"`
	Sidecars []string      `json:"sidecars"` // edit files and a Live Photo video that move with the photo
}

// CancelDeduplicate allows the frontend to abort an ongoing deduplication process.
func (a *App) CancelDeduplicate() {
	a.dedupeMutex.Lock()
	defer a.dedupeMutex.Unlock()
	if a.dedupeCancel != nil {
		a.dedupeCancel()
		a.dedupeCancel = nil
	}
}

// PhotoEXIF contains EXIF metadata for display in the viewer panel.
type PhotoEXIF struct {
	Camera    string `json:"camera"`
	Lens      string `json:"lens"`
	ISO       string `json:"iso"`
	Aperture  string `json:"aperture"`
	Shutter   string `json:"shutter"`
	DateTaken string `json:"dateTaken"`
}

// GetPhotoEXIF extracts EXIF metadata from a photo.
func (a *App) GetPhotoEXIF(path string) (_ *PhotoEXIF, err error) {
	_, end, err := a.begin("photo details")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	info, err := dedupe.ExtractFullEXIF(path)
	if err != nil {
		return nil, err
	}
	return &PhotoEXIF{
		Camera:    info.Camera,
		Lens:      info.Lens,
		ISO:       info.ISO,
		Aperture:  info.Aperture,
		Shutter:   info.Shutter,
		DateTaken: info.DateTaken,
	}, nil
}

// SetPhotoRating persists a star rating (0-5) for a photo.
func (a *App) SetPhotoRating(path string, rating int) error {
	if rating < 0 || rating > 5 {
		return fmt.Errorf("rating must be between 0 and 5")
	}
	asked := a.askedAbout([]string{path})
	if err := a.store.SaveRating(path, rating); err != nil {
		return err
	}
	a.ratedByHand([]string{path}, asked)
	return nil
}

// SetPhotoRatings gives photos the same star rating (0-5), all of them or none.
func (a *App) SetPhotoRatings(paths []string, rating int) (err error) {
	_, end, err := a.begin("rating photos")
	if err != nil {
		return err
	}
	defer end(&err)
	if rating < 0 || rating > 5 {
		return fmt.Errorf("rating must be between 0 and 5")
	}
	logger.Log.Debug("app: rating photos", "photos", len(paths), "rating", rating)
	asked := a.askedAbout(paths)
	if err := a.store.SaveRatings(paths, rating); err != nil {
		return fmt.Errorf("failed to rate %d photos: %w", len(paths), err)
	}
	a.ratedByHand(paths, asked)
	return nil
}

// GetRatingsForDirectory retrieves all ratings for photos in a directory.
func (a *App) GetRatingsForDirectory(dirPath string) (map[string]int, error) {
	return a.store.GetRatingsInDirectory(dirPath)
}

// DedupStatus holds information about existing dedup results for a directory.
type DedupStatus struct {
	HasDuplicates  bool          `json:"hasDuplicates"`
	DuplicateCount int           `json:"duplicateCount"`
	Duplicates     []model.Photo `json:"duplicates"`
	UndoCount      int           `json:"undoCount"` // files that UndoDuplicateMove would restore
}

// CheckDedupStatus checks if a directory has an existing "duplicates" subfolder
// and returns its contents. This allows the frontend to auto-detect previous
// dedup results without re-running the process.
func (a *App) CheckDedupStatus(dirPath string) (_ *DedupStatus, err error) {
	_, end, err := a.begin("duplicates check")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	undoable, err := a.store.GetLastDuplicateMoves(filepath.Clean(dirPath))
	if err != nil {
		return nil, fmt.Errorf("failed to check for undoable moves: %w", err)
	}

	dupeDir := filepath.Join(dirPath, dedupe.DuplicatesDirName)
	info, err := os.Stat(dupeDir)
	if err != nil || !info.IsDir() {
		return &DedupStatus{UndoCount: len(undoable)}, nil
	}

	// Scan the duplicates directory for photos
	var duplicates []model.Photo
	entries, err := os.ReadDir(dupeDir)
	if err != nil {
		return &DedupStatus{UndoCount: len(undoable)}, nil
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		isImage := raw.ImageExtensions()[ext]
		if isImage {
			fInfo, err := entry.Info()
			if err != nil {
				continue
			}
			p := model.Photo{
				Path:    filepath.Join(dupeDir, entry.Name()),
				Size:    fInfo.Size(),
				TakenAt: fInfo.ModTime(),
			}
			// Try to get actual date taken from EXIF
			if date, valid := dedupe.ExtractDateTaken(p.Path); valid {
				p.TakenAt = date
			}
			duplicates = append(duplicates, p)
		}
	}

	return &DedupStatus{
		HasDuplicates:  len(duplicates) > 0,
		DuplicateCount: len(duplicates),
		Duplicates:     duplicates,
		UndoCount:      len(undoable),
	}, nil
}

// FindDuplicates runs perceptual hashing, quality scoring and sorting, and
// returns the moves it proposes. It does not move anything: the user reviews the
// result first, and MoveDuplicates then carries it out.
func (a *App) FindDuplicates(path string, similarityThreshold int) (_ *DedupeResult, err error) {
	appCtx, end, err := a.begin("duplicate scan")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, finish, err := a.startDedupeRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := a.startDedupeJob(ctx, jobDuplicates, path)
	defer job.Finish(ctx, &err)
	return a.findDuplicates(ctx, path, similarityThreshold, progress)
}

func (a *App) findDuplicates(appCtx context.Context, path string, similarityThreshold int, emitProgress func(current, total int, message string)) (*DedupeResult, error) {
	logger.Log.Info("Scanning directory for duplicates", "path", path)
	_ = a.store.AddRecent(path)
	a.setDuplicatePlan(duplicatePlan{}) // a failed scan must not leave an old plan usable

	// 8 is a good default threshold for dHash.
	if similarityThreshold <= 0 {
		similarityThreshold = 8
	}

	// Pre-scan for RAW+JPEG pairing
	emitProgress(0, 0, "Scanning directory...")
	scannedPhotos, scanErr := scanner.ScanDirectory(path)
	if scanErr != nil {
		logger.Log.Warn("raw: pre-scan failed, proceeding without pairing", "error", scanErr)
		scannedPhotos = nil
	}
	if scannedPhotos != nil {
		scannedPhotos = raw.PairRAWJPEG(scannedPhotos)
	}

	// Build RAW metadata lookup map
	rawMeta := make(map[string]model.Photo)
	for i := range scannedPhotos {
		if scannedPhotos[i].IsRAW || scannedPhotos[i].IsRAWCompanion {
			rawMeta[scannedPhotos[i].Path] = scannedPhotos[i]
		}
	}

	// Pre-extract EXIF dates in parallel to avoid repeated file reads later
	emitProgress(0, len(scannedPhotos), "Extracting photo dates...")
	var dateMu sync.Mutex
	dateCache := make(map[string]time.Time)

	var dateCount int32
	eg := new(errgroup.Group)
	eg.SetLimit(stdruntime.NumCPU())
	for i := range scannedPhotos {
		photoPath := scannedPhotos[i].Path
		eg.Go(func() error {
			if appCtx.Err() != nil {
				return appCtx.Err()
			}
			// A photo that breaks the reader has no date, like one without EXIF data.
			_ = safely.Do("photo date", func() error {
				date, valid := dedupe.ExtractDateTaken(photoPath)
				if valid {
					dateMu.Lock()
					dateCache[photoPath] = date
					dateMu.Unlock()
				}
				return nil
			})
			count := atomic.AddInt32(&dateCount, 1)
			if int(count)%10 == 0 || int(count) == len(scannedPhotos) {
				emitProgress(int(count), len(scannedPhotos), "Extracting photo dates...")
			}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	logger.Log.Info("dedup: date extraction complete", "total", len(scannedPhotos), "withDates", len(dateCache))

	thumbnailDir := ""
	if a.thumbCache != nil {
		thumbnailDir = a.thumbCache.CacheDir()
	}

	groups, err := dedupe.FindDuplicates(appCtx, path, similarityThreshold, thumbnailDir, emitProgress)
	if err != nil {
		return nil, err
	}

	// 2. Select the best quality photo in each group to represent the unique
	// Build AI score lookup if scoring is enabled and has results.
	var aiScoreFn dedupe.AIScoreFunc
	if a.config().AIScoringEnabled && a.registry != nil && a.registry.Available() {
		aiScoreFn = a.comparableScores
	}

	groups, err = dedupe.SelectKeepers(appCtx, groups, similarityThreshold, thumbnailDir, emitProgress, aiScoreFn)
	if err != nil {
		return nil, err
	}

	// 3. Sort groups chronologically
	emitProgress(0, len(groups), "Sorting by date...")
	err = dedupe.SortGroupsByDate(appCtx, groups, dateCache)
	if err != nil {
		return nil, err
	}

	// 4. Structure data for the frontend
	emitProgress(0, 0, "Building results...")
	res := &DedupeResult{
		UniquePhotos:    make([]model.Photo, 0, len(groups)),
		DuplicateGroups: make([]DuplicateGroup, 0),
	}

	// describe returns the frontend data for one file, or false if it is unreadable.
	describe := func(filePath string) (model.Photo, bool) {
		info, err := os.Stat(filePath)
		if err != nil {
			logger.Log.Warn("dedup: skipping unreadable file", "path", filePath, "error", err)
			return model.Photo{}, false
		}
		date, hasCachedDate := dateCache[filePath]
		if !hasCachedDate {
			date = info.ModTime() // fallback
		}
		photo := model.Photo{Path: filePath, Size: info.Size(), TakenAt: date}

		// Propagate RAW metadata from pre-scan pairing
		if meta, ok := rawMeta[filePath]; ok {
			photo.IsRAW = meta.IsRAW
			photo.RAWFormat = meta.RAWFormat
			photo.CompanionPath = meta.CompanionPath
			photo.IsRAWCompanion = meta.IsRAWCompanion
		}
		return photo, true
	}

	compared := make(map[string]bool)
	for _, g := range groups {
		for _, p := range g.Photos {
			for _, filePath := range p.PhotoFiles() {
				compared[filePath] = true
			}
		}
	}
	for i := range scannedPhotos {
		if p := &scannedPhotos[i]; !p.IsVideo && !compared[p.Path] {
			logger.Log.Warn("dedup: photo was not compared", "path", p.Path)
			res.NotCompared++
		}
	}

	plan := duplicatePlan{dir: filepath.Clean(path), shotOf: make(map[string]int)}
	for _, g := range groups {
		var group DuplicateGroup
		for _, p := range g.Photos {
			shot := DuplicateShot{Sidecars: append([]string{}, p.Sidecars...)}
			complete := true
			for _, filePath := range p.PhotoFiles() {
				photo, ok := describe(filePath)
				if !ok {
					complete = false
					continue
				}
				shot.Files = append(shot.Files, photo)
			}
			switch {
			case p.IsUnique:
				res.UniquePhotos = append(res.UniquePhotos, shot.Files...)
				// A photo with an unreadable file is no reason to move the others.
				if complete {
					group.Keep = shot
				}
			case complete:
				group.Duplicates = append(group.Duplicates, shot)
			}
		}
		if len(group.Duplicates) == 0 || len(group.Keep.Files) == 0 {
			continue
		}
		res.DuplicateGroups = append(res.DuplicateGroups, group)
		for _, shot := range group.Duplicates {
			files := make([]string, 0, len(shot.Files)+len(shot.Sidecars))
			for i := range shot.Files {
				files = append(files, shot.Files[i].Path)
			}
			files = append(files, shot.Sidecars...)
			for _, file := range files {
				plan.shotOf[file] = len(plan.shots)
			}
			plan.shots = append(plan.shots, files)
		}
	}
	a.setDuplicatePlan(plan)
	logger.Log.Info("dedup: scan complete", "groups", len(res.DuplicateGroups), "proposedMoves", len(plan.shots))

	return res, nil
}
