package app

import (
	"cullsnap/internal/logger"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	layoutKey = "window_layout"
	// maxLayoutBytes is far above what the window saves. It only stops a page that
	// misbehaves from filling the database.
	maxLayoutBytes = 4096
)

// GetLayout returns the pane sizes and view that the window saved, or "" if it has
// saved none. The window checks each value, so nothing is interpreted here.
func (a *App) GetLayout() (string, error) {
	layout, err := a.store.GetConfig(layoutKey)
	if err != nil {
		return "", fmt.Errorf("failed to read the window layout: %w", err)
	}
	return layout, nil
}

// SaveLayout keeps the pane sizes and view for the next start. They are in the
// database and not in the web view's own storage, which would ignore
// CULLSNAP_DATA_DIR.
func (a *App) SaveLayout(layout string) error {
	if len(layout) > maxLayoutBytes {
		return fmt.Errorf("window layout of %d bytes is too large", len(layout))
	}
	if !strings.HasPrefix(layout, "{") || !json.Valid([]byte(layout)) {
		return fmt.Errorf("window layout is not a JSON object")
	}
	if err := a.store.SetConfig(layoutKey, layout); err != nil {
		return fmt.Errorf("failed to save the window layout: %w", err)
	}
	logger.Log.Debug("app: saved window layout", "layout", layout)
	return nil
}

// FolderExists reports whether a folder can still be found. A recent folder can have
// been deleted, or be on a drive that is not plugged in.
func (a *App) FolderExists(dirPath string) bool {
	info, err := os.Stat(dirPath)
	return err == nil && info.IsDir()
}

// RemoveRecentFolder takes a folder off the list of recent folders. It does not touch
// the folder itself.
func (a *App) RemoveRecentFolder(dirPath string) error {
	if err := a.store.RemoveRecent(dirPath); err != nil {
		return fmt.Errorf("failed to remove the recent folder: %w", err)
	}
	logger.Log.Debug("app: removed a recent folder", "path", dirPath)
	return nil
}
