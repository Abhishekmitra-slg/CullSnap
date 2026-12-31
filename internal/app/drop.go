package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/scanner"
	"os"
	"path/filepath"
)

// DroppedFolder returns the folder to open for what was dropped on the window: the
// first folder, or else the folder of the first photo or video. It returns ""
// for anything else. The window decides whether it opens it, and does that the
// same way as for a chosen folder.
func (a *App) DroppedFolder(paths []string) (dir string, err error) {
	_, end, err := a.begin("dropped files")
	if err != nil {
		return "", err
	}
	defer end(&err)

	var ofPhoto string
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			logger.Log.Debug("app: cannot read a dropped path", "path", path, "error", statErr)
			continue
		}
		if info.IsDir() {
			return filepath.Clean(path), nil
		}
		if ofPhoto == "" && scanner.IsSupportedExt(filepath.Ext(path)) {
			ofPhoto = filepath.Dir(path)
		}
	}
	return ofPhoto, nil
}
