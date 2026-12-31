package app

import (
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/shirou/gopsutil/v3/disk"
)

const exportDestinationKey = "export_destination"

// ExportPlace is what the export sheet says about where the files go.
type ExportPlace struct {
	// Destination is the given folder, or else the one of the last export, or empty.
	Destination string `json:"destination"`
	// FolderExists reports that the new folder is there already. Files are added to
	// it and nothing in it is replaced.
	FolderExists bool `json:"folderExists"`
	// Missing reports that the destination can't be found, so nothing can go there.
	Missing bool `json:"missing"`
	// FreeBytes is the free space of the drive, or -1 if it can't be read.
	FreeBytes int64 `json:"freeBytes"`
}

// GetExportPlace describes where an export would go. An empty destDir stands for the
// destination of the last export.
func (a *App) GetExportPlace(destDir, folderName string) (place ExportPlace, err error) {
	_, end, err := a.begin("export destination")
	if err != nil {
		return ExportPlace{}, err
	}
	defer end(&err)

	if destDir == "" {
		destDir, err = a.store.GetConfig(exportDestinationKey)
		if err != nil {
			return ExportPlace{}, fmt.Errorf("failed to read the last export destination: %w", err)
		}
	}
	place = ExportPlace{Destination: destDir, FreeBytes: -1}
	if destDir == "" {
		return place, nil
	}
	if !isDir(destDir) {
		place.Missing = true
		return place, nil
	}
	if folderName != "" {
		_, statErr := os.Stat(filepath.Join(destDir, folderName))
		place.FolderExists = statErr == nil
	}
	if usage, usageErr := disk.Usage(destDir); usageErr == nil {
		place.FreeBytes = int64(min(usage.Free, uint64(1)<<62))
	} else {
		logger.Log.Debug("export: cannot read the free space", "dir", destDir, "error", usageErr)
	}
	return place, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// rememberExportDestination offers this destination again at the next export. The
// export itself must not fail for it.
func (a *App) rememberExportDestination(destDir string) {
	if err := a.store.SetConfig(exportDestinationKey, destDir); err != nil {
		logger.Log.Warn("export: failed to remember the destination", "error", err)
	}
}

// SetSetting changes one setting and saves it. Only the named value changes, so that
// two quick changes, or a window with an old copy of the settings, undo nothing.
func (a *App) SetSetting(key, value string) (err error) {
	_, end, err := a.begin("saving a setting")
	if err != nil {
		return err
	}
	defer end(&err)

	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()
	cfg := *a.config()
	var target *bool
	switch key {
	case "exportSidecars":
		target = &cfg.ExportSidecars
	case "exportLiveVideo":
		target = &cfg.ExportLiveVideo
	case "exportRAW":
		target = &cfg.ExportRAW
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	if *target, err = strconv.ParseBool(value); err != nil {
		return fmt.Errorf("setting %s is on or off, not %q: %w", key, value, err)
	}
	if err := a.store.SetConfig(key, strconv.FormatBool(*target)); err != nil {
		return fmt.Errorf("failed to save %s: %w", key, err)
	}
	a.settings.current.Store(&cfg)
	logger.Log.Debug("app: setting saved", "key", key, "value", value)
	return nil
}
