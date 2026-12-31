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
			if folder := folderToOpen(path); folder != "" {
				return folder, nil
			}
			continue
		}
		if ofPhoto == "" && scanner.IsSupportedExt(filepath.Ext(path)) {
			ofPhoto = folderToOpen(filepath.Dir(path))
		}
	}
	return ofPhoto, nil
}

// folderToOpen returns the folder that a dropped folder stands for, or "" for one
// that is not opened.
func folderToOpen(dir string) string {
	dir = filepath.Clean(dir)
	// A scan does not follow a link it starts at, and would find the folder empty.
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(dir)
		if err != nil {
			logger.Log.Debug("app: cannot follow a dropped link", "path", dir, "error", err)
			return ""
		}
		dir = target
	}
	// A Windows junction is not a link to Go, and a scan does not follow it either.
	// Other irregular folders, such as OneDrive's, are not links and stay.
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeIrregular != 0 {
		if target, err := os.Readlink(dir); err == nil && filepath.IsAbs(target) {
			dir = filepath.Clean(target)
		}
	}
	// A dropped web link can arrive as "/" on a Mac, and opening that would read the
	// whole disk and let the media server serve it. A Windows drive such as E:\ is a
	// memory card, and stays.
	if dir == "/" {
		logger.Log.Debug("app: the root of the disk is not opened from a drop")
		return ""
	}
	return dir
}
