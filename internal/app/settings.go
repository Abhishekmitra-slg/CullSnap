package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	stdruntime "runtime"
	"sync"
	"sync/atomic"
)

// settings holds the configuration in use. Background work reads it while the user
// changes it, so a stored AppConfig never changes: an update replaces all of it.
type settings struct {
	mu      sync.Mutex // held while the configuration is replaced and saved
	current atomic.Pointer[AppConfig]
}

// config returns the settings in use, which must not be changed. It is never nil.
func (a *App) config() *AppConfig {
	if cfg := a.settings.current.Load(); cfg != nil {
		return cfg
	}
	layout, _ := a.layout() // logged there
	cfg := AppConfig{ExportSidecars: true, ExportLiveVideo: true}
	cfg.keepUsable(layout)
	return &cfg
}

// keepUsable replaces values that would stop the app from working. Zero workers, for
// example, would never create a thumbnail.
func (cfg *AppConfig) keepUsable(layout paths.Layout) {
	cfg.MaxConnections = max(cfg.MaxConnections, 10)
	// More workers than processors only cost memory.
	maxWorkers := max(stdruntime.NumCPU(), 2)
	if cfg.ThumbnailWorkers > maxWorkers {
		logger.Log.Info("app: capping ThumbnailWorkers to CPU count",
			"configured", cfg.ThumbnailWorkers, "maxWorkers", maxWorkers)
	}
	cfg.ThumbnailWorkers = min(max(cfg.ThumbnailWorkers, 2), maxWorkers)
	cfg.ScannerWorkers = min(max(cfg.ScannerWorkers, 1), 8)
	if cfg.ServerIdleTimeoutSec < 1 {
		cfg.ServerIdleTimeoutSec = 30
	}
	if cfg.MaxCloudCacheMB <= 0 {
		cfg.MaxCloudCacheMB = defaultCloudCacheMB
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = layout.Thumbs()
	}
	if cfg.AutoUpdate == "" {
		cfg.AutoUpdate = "notify"
	}
	if cfg.AIProvider == "" {
		cfg.AIProvider = "local"
	}
}
