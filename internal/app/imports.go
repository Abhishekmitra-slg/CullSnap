package app

import (
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const importsDirKey = "importsDir"

// userError is shown to the user as it stands, so it is written as a sentence.
type userError string

func (e userError) Error() string { return string(e) }

// UserMessage makes a failed job show the error as it stands.
func (e userError) UserMessage() string { return string(e) }

// countedPhotos is "1 photo" or "n photos".
func countedPhotos(n int) string {
	if n == 1 {
		return "1 photo"
	}
	return fmt.Sprintf("%d photos", n)
}

const errImportsBusy = userError("CullSnap is already importing or changing the imports folder. Try again when it has finished.")

func unavailableImportsDir(dir string) error {
	return userError(fmt.Sprintf("The imports folder %s is not available. Connect its drive or choose another one in Settings.", dir))
}

// ImportsStatus describes the folder that imported photos go to.
type ImportsStatus struct {
	Dir          string            `json:"dir"`
	IsDefault    bool              `json:"isDefault"`
	Exists       bool              `json:"exists"`
	SyncProvider string            `json:"syncProvider"` // "" if the folder is not synced
	Problem      string            `json:"problem"`      // why the folder cannot be used now, "" if it can
	TotalBytes   int64             `json:"totalBytes"`
	DeviceStats  map[string]int64  `json:"deviceStats"` // serial -> bytes
	DevicePaths  map[string]string `json:"devicePaths"` // serial -> import folder
	EarlierDirs  []string          `json:"earlierDirs"` // cache folders that still hold photos of earlier versions
}

// importsDir returns the folder that imported photos go to. The default is not
// stored, so it follows the Pictures folder if the system moves that.
func (a *App) importsDir() (dir string, isDefault bool, err error) {
	if dir := a.config().ImportsDir; dir != "" {
		return dir, false, nil
	}
	layout, err := a.layout()
	if err != nil {
		return "", false, err
	}
	return layout.DefaultImports(), true, nil
}

// earlierImportsDirs returns the folders where earlier versions kept imported
// photos. They are in the cache, so a tool that cleans up caches can delete them.
func (a *App) earlierImportsDirs() ([]string, error) {
	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, cache := range []string{a.config().CacheDir, layout.Thumbs()} {
		dir := filepath.Join(cache, "imports")
		if filepath.IsAbs(cache) && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs, nil
}

// prepareImportsDir returns the imports folder, ready for an import from serial.
func (a *App) prepareImportsDir(serial string) (string, error) {
	dir, isDefault, err := a.importsDir()
	if err != nil {
		return "", err
	}
	// Before anything is written, including the folder itself.
	if err := checkImportTarget(serial, dir); err != nil {
		return "", err
	}
	return readyImportsDir(dir, isDefault)
}

// usableImportsDir returns the imports folder, ready to take files.
func (a *App) usableImportsDir() (string, error) {
	dir, isDefault, err := a.importsDir()
	if err != nil {
		return "", err
	}
	return readyImportsDir(dir, isDefault)
}

// readyImportsDir creates the default folder. A chosen one has to exist.
func readyImportsDir(dir string, isDefault bool) (string, error) {
	if isDefault {
		if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the user's own Pictures folder
			return "", imports.WriteError(dir, err)
		}
	} else if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		// Usually an unplugged drive. Creating the folder would put the photos on
		// another disk, and so would falling back to the default.
		logger.Log.Warn("imports: chosen folder is not available", "dir", dir, "error", err)
		return "", unavailableImportsDir(dir)
	}
	if err := imports.CheckWritable(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// ChooseImportsFolder asks the user for a new imports folder. Photos that are
// already imported stay where they are.
func (a *App) ChooseImportsFolder() (ImportsStatus, error) {
	if err := a.waitReady(); err != nil {
		return ImportsStatus{}, err
	}
	options := wailsRuntime.OpenDialogOptions{
		Title:                "Choose Where to Create the CullSnap Imports Folder",
		CanCreateDirectories: true,
	}
	// The dialog fails to open on a folder that does not exist.
	if current, _, err := a.importsDir(); err == nil {
		if info, err := os.Stat(current); err == nil && info.IsDir() {
			options.DefaultDirectory = current
		}
	}
	dir, err := wailsRuntime.OpenDirectoryDialog(a.appContext(), options)
	if err != nil {
		logger.Log.Error("imports: folder dialog failed", "error", err)
		return ImportsStatus{}, fmt.Errorf("open folder dialog: %w", err)
	}
	return a.useImportsFolder(dir)
}

// useImportsFolder is the part of ChooseImportsFolder after the dialog. An empty
// dir means that the dialog was cancelled.
func (a *App) useImportsFolder(dir string) (ImportsStatus, error) {
	if dir == "" {
		return a.GetImportsStatus()
	}
	if err := a.changeImportsDir(func() (string, error) {
		layout, err := a.layout()
		if err != nil {
			return "", err
		}
		forbidden := []string{layout.Config, layout.Cache, layout.Runtime, os.TempDir(), a.config().CacheDir}
		if err := imports.CheckFolder(dir, forbidden); err != nil {
			return "", err
		}
		created, err := createImportsDirIn(dir)
		if err != nil {
			return "", err
		}
		// It may have existed before, as a link to a folder that is refused. Go
		// cannot tell where a Windows junction leads, so any link is refused.
		// The mode does not say what is a link: OneDrive folders look irregular too.
		if target, err := os.Readlink(created); err == nil {
			logger.Log.Warn("imports: chosen folder is a link", "dir", created, "target", target)
			return "", userError(fmt.Sprintf("%s is a link to another folder. Choose a folder that does not contain it.", created))
		}
		if err := imports.CheckFolder(created, forbidden); err != nil {
			return "", err
		}
		return created, nil
	}); err != nil {
		return ImportsStatus{}, err
	}
	return a.GetImportsStatus()
}

// UseDefaultImportsFolder sends new imports to the default folder again.
func (a *App) UseDefaultImportsFolder() (ImportsStatus, error) {
	if err := a.waitReady(); err != nil {
		return ImportsStatus{}, err
	}
	if err := a.changeImportsDir(func() (string, error) { return "", nil }); err != nil {
		return ImportsStatus{}, err
	}
	return a.GetImportsStatus()
}

// createImportsDirIn returns the imports folder inside parent, the folder the user
// chose. Imports get a folder of their own, so that the photos already in parent
// are not taken for imported ones. If the user chose such a folder, it is used.
func createImportsDirIn(parent string) (string, error) {
	if strings.EqualFold(filepath.Base(parent), paths.ImportsDirName) {
		return parent, nil
	}
	dir := filepath.Join(parent, paths.ImportsDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the user's own folder
		return "", imports.WriteError(parent, err)
	}
	return dir, nil
}

// changeImportsDir saves the folder that choose returns, unless it fails or an
// import is running. An empty folder means the default.
func (a *App) changeImportsDir(choose func() (string, error)) error {
	if !a.importsMu.TryLock() {
		return errImportsBusy
	}
	defer a.importsMu.Unlock()
	dir, err := choose()
	if err != nil {
		logger.Log.Warn("imports: folder rejected", "error", err)
		return err
	}

	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()
	if err := a.store.SetConfig(importsDirKey, dir); err != nil {
		logger.Log.Error("imports: failed to save folder", "dir", dir, "error", err)
		return fmt.Errorf("save the imports folder: %w", err)
	}
	cfg := *a.config()
	cfg.ImportsDir = dir
	a.settings.current.Store(&cfg)
	logger.Log.Info("imports: folder changed", "dir", dir)
	return nil
}

// GetImportsStatus returns the imports folder and how much it holds.
func (a *App) GetImportsStatus() (_ ImportsStatus, err error) {
	ctx, end, err := a.begin("import usage")
	if err != nil {
		return ImportsStatus{}, err
	}
	defer end(&err)

	dir, isDefault, err := a.importsDir()
	if err != nil {
		return ImportsStatus{}, err
	}
	status := ImportsStatus{
		Dir:          dir,
		IsDefault:    isDefault,
		SyncProvider: imports.SyncProvider(dir),
		DeviceStats:  make(map[string]int64),
		DevicePaths:  make(map[string]string),
		EarlierDirs:  []string{},
	}
	earlier, err := a.earlierImportsDirs()
	if err != nil {
		return ImportsStatus{}, err
	}
	for _, earlierDir := range earlier {
		if imports.HoldsImports(earlierDir) {
			status.EarlierDirs = append(status.EarlierDirs, earlierDir)
		}
	}

	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !isDefault { // the default is created by the first import
			status.Problem = unavailableImportsDir(dir).Error()
		}
		return status, nil
	case err != nil:
		status.Problem = fmt.Sprintf("Cannot open the imports folder %s: %v", dir, err)
		return status, nil
	case !info.IsDir():
		status.Problem = fmt.Sprintf("%s is not a folder.", dir)
		return status, nil
	}
	status.Exists = true
	if err := imports.CheckWritable(dir); err != nil {
		status.Problem = err.Error()
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		logger.Log.Error("imports: failed to read folder", "dir", dir, "error", err)
		status.Problem = fmt.Sprintf("Cannot read the imports folder %s: %v", dir, err)
		return status, nil
	}
	for _, entry := range entries {
		// An unfinished copy of a move is not a device.
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), imports.HiddenPrefix) {
			continue
		}
		deviceDir := filepath.Join(dir, entry.Name())
		var deviceTotal int64
		walkErr := filepath.Walk(deviceDir, func(_ string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !info.IsDir() {
				deviceTotal += info.Size()
			}
			return nil
		})
		if walkErr != nil {
			logger.Log.Error("imports: failed to walk device folder", "dir", deviceDir, "error", walkErr)
			continue
		}
		status.DeviceStats[entry.Name()] = deviceTotal
		status.DevicePaths[entry.Name()] = deviceDir
		status.TotalBytes += deviceTotal
	}

	logger.Log.Debug("imports: status", "dir", dir, "totalBytes", status.TotalBytes, "devices", len(status.DeviceStats))
	return status, nil
}
