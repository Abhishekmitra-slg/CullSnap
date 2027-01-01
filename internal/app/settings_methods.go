package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"cullsnap/internal/vlm"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
)

// appSetting is one value that SetSetting can change: the name it is saved under,
// how it is read from the text the window sends, and how it is written as text.
type appSetting struct {
	storeKey string
	set      func(cfg *AppConfig, value string) error
	get      func(cfg *AppConfig) string
}

func switchSetting(storeKey string, field func(*AppConfig) *bool) appSetting {
	return appSetting{
		storeKey: storeKey,
		set: func(cfg *AppConfig, value string) error {
			on, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("it is on or off, not %q: %w", value, err)
			}
			*field(cfg) = on
			return nil
		},
		get: func(cfg *AppConfig) string { return strconv.FormatBool(*field(cfg)) },
	}
}

func numberSetting(storeKey string, lowest, highest int, field func(*AppConfig) *int) appSetting {
	return appSetting{
		storeKey: storeKey,
		set: func(cfg *AppConfig, value string) error {
			number, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("it is a whole number, not %q: %w", value, err)
			}
			if number < lowest || number > highest {
				return fmt.Errorf("it is from %d to %d, not %d", lowest, highest, number)
			}
			*field(cfg) = number
			return nil
		},
		get: func(cfg *AppConfig) string { return strconv.Itoa(*field(cfg)) },
	}
}

// The keys are the names the settings have in the window (the JSON names of AppConfig).
var appSettings = map[string]appSetting{
	"autoUpdate": {
		storeKey: "autoUpdate",
		set: func(cfg *AppConfig, value string) error {
			switch value {
			case "off", "notify", "auto":
				cfg.AutoUpdate = value
				return nil
			}
			return fmt.Errorf("it is off, notify or auto, not %q", value)
		},
		get: func(cfg *AppConfig) string { return cfg.AutoUpdate },
	},
	"ratingsInXMP":        switchSetting(ratingsInXMPKey, func(c *AppConfig) *bool { return &c.RatingsInXMP }),
	"useNativeSips":       switchSetting("useNativeSips", func(c *AppConfig) *bool { return &c.UseNativeSips }),
	"aiScoringEnabled":    switchSetting("ai_scoring_enabled", func(c *AppConfig) *bool { return &c.AIScoringEnabled }),
	"keepAIEngineRunning": switchSetting(vlm.ConfigKeyKeepAlive, func(c *AppConfig) *bool { return &c.KeepAIEngineRunning }),
	"exportSidecars":      switchSetting("exportSidecars", func(c *AppConfig) *bool { return &c.ExportSidecars }),
	"exportLiveVideo":     switchSetting("exportLiveVideo", func(c *AppConfig) *bool { return &c.ExportLiveVideo }),
	"exportRAW":           switchSetting("exportRAW", func(c *AppConfig) *bool { return &c.ExportRAW }),
	"exportDatePrefix":    switchSetting("exportDatePrefix", func(c *AppConfig) *bool { return &c.ExportDatePrefix }),
	"maxCloudCacheMB":     numberSetting("maxCloudCacheMB", 1024, 50*1024, func(c *AppConfig) *int { return &c.MaxCloudCacheMB }),
	"maxConnections":      numberSetting("maxConnections", 10, 50, func(c *AppConfig) *int { return &c.MaxConnections }),
	"thumbnailWorkers":    numberSetting("thumbnailWorkers", 2, 8, func(c *AppConfig) *int { return &c.ThumbnailWorkers }),
	"scannerWorkers":      numberSetting("scannerWorkers", 1, 8, func(c *AppConfig) *int { return &c.ScannerWorkers }),
}

// SetSetting changes one setting and saves it. Only the named value changes, so that
// two quick changes, or a window with an old copy of the settings, undo nothing.
func (a *App) SetSetting(key, value string) (err error) {
	_, end, err := a.begin("saving a setting")
	if err != nil {
		return err
	}
	defer end(&err)

	setting, known := appSettings[key]
	if !known {
		return fmt.Errorf("unknown setting %q", key)
	}
	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()
	layout, err := a.layout()
	if err != nil {
		return err
	}
	cfg := *a.config()
	ratingsWere := cfg.RatingsInXMP
	if err := setting.set(&cfg, value); err != nil {
		return fmt.Errorf("failed to change %s: %w", key, err)
	}
	cfg.keepUsable(layout) // such as more thumbnail workers than processors
	if err := a.store.SetConfig(setting.storeKey, setting.get(&cfg)); err != nil {
		return fmt.Errorf("failed to save %s: %w", key, err)
	}
	a.settings.current.Store(&cfg)
	logger.Log.Debug("app: setting saved", "key", key, "value", setting.get(&cfg))

	switch key {
	case "keepAIEngineRunning":
		a.keepEngineRunning(cfg.KeepAIEngineRunning)
	case "ratingsInXMP":
		if cfg.RatingsInXMP != ratingsWere {
			a.ratings.FilesSwitched()
		}
	case "maxCloudCacheMB":
		if a.mirrorManager != nil && a.mirrorManager.Cache != nil {
			a.mirrorManager.Cache.SetMaxCacheMB(cfg.MaxCloudCacheMB)
		}
	}
	return nil
}

// forgetAIPreferences brings the score weights and the custom instructions that are in
// use back to their defaults, after a reset has deleted the saved ones.
func (a *App) forgetAIPreferences() {
	if a.pipeline != nil {
		a.pipeline.SetWeights(scoring.DefaultWeights())
	}
	if a.vlmManager != nil {
		a.vlmManager.SetCustomInstructions("")
	}
}

// CacheSizes is the disk space of the pictures that CullSnap makes for itself. They are
// made again when they are needed.
type CacheSizes struct {
	ThumbnailBytes int64 `json:"thumbnailBytes"`
	PreviewBytes   int64 `json:"previewBytes"`
}

// GetCacheSizes reports how much space thumbnails and prepared pictures take.
func (a *App) GetCacheSizes() (sizes CacheSizes, err error) {
	_, end, err := a.begin("measuring the cache")
	if err != nil {
		return CacheSizes{}, err
	}
	defer end(&err)

	layout, err := a.layout()
	if err != nil {
		return CacheSizes{}, err
	}
	// Photos imported with earlier versions can still be below the thumbnails folder.
	// They are not thumbnails and must not be counted as space that can be spared.
	// The folder in use can differ from the default: the setting is saved. Cloud
	// mirrors can lie below it too, and have a limit of their own.
	thumbs := layout.Thumbs()
	if a.thumbCache != nil {
		thumbs = a.thumbCache.CacheDir()
	}
	sizes.ThumbnailBytes = sizeOfFiles(thumbs, filepath.Join(thumbs, "imports"), filepath.Join(thumbs, "cloud"))
	sizes.PreviewBytes = sizeOfFiles(layout.Previews())
	return sizes, nil
}

// sizeOfFiles adds up the files below dir, without the folders in skip. What can't be read
// is left out: the figure is for information only.
func sizeOfFiles(dir string, skip ...string) int64 {
	var total int64
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			logger.Log.Debug("cache size: cannot read", "path", path, "error", walkErr)
			return nil
		}
		if entry.IsDir() {
			if slices.Contains(skip, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		logger.Log.Debug("cache size: incomplete", "dir", dir, "error", err)
	}
	return total
}
