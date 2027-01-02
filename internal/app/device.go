package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/device"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"sync"
)

// GetConnectedDevices returns the list of currently connected Apple mobile devices.
func (a *App) GetConnectedDevices() []device.Device {
	if a.waitReady() != nil || a.deviceDetector == nil {
		logger.Log.Debug("device: GetConnectedDevices called but detector is nil")
		return nil
	}
	devices := a.deviceDetector.ConnectedDevices()
	logger.Log.Debug("device: GetConnectedDevices", "count", len(devices))
	return devices
}

// checkImportTarget is a variable so that tests can stand in for a device.
var checkImportTarget = device.CheckTarget

// importDevice is a variable so that tests can stand in for a device.
var importDevice = device.ImportFromDevice

var errImportCancelled = errors.New("import cancelled by the user")

// deviceImportState belongs to the running device import, if there is one.
type deviceImportState struct {
	mu        sync.Mutex // guards the fields below
	serial    string
	cancel    context.CancelFunc // nil if nothing is being imported
	cancelled bool               // by CancelImport, not because the app is closing
}

// ImportFromDevice imports photos from a connected device into the imports
// folder. Returns the import directory path. On partial failure the directory
// may still contain some imported files. A cancel by the user is not an error.
func (a *App) ImportFromDevice(serial string) (dir string, err error) {
	ctx, end, err := a.begin("device import")
	if err != nil {
		return "", err
	}
	defer end(&err)
	defer func() {
		if err == nil && dir != "" {
			a.broughtForRequest(actions.AskImport)
		}
	}()
	job := a.jobs.Start(jobImport, "", unitPhotos, func() {
		if cancelErr := a.CancelImport(serial); cancelErr != nil {
			logger.Log.Warn("device: failed to cancel import", "serial", serial, "error", cancelErr)
		}
	})
	defer job.Finish(ctx, &err)

	importDir, count, err := a.importFromDevice(ctx, serial)
	job.Progress(int64(count), 0, "")
	if errors.Is(err, errImportCancelled) {
		job.End(context.Canceled)
		logger.Log.Info("device: import cancelled", "serial", serial, "files", count, "path", importDir, "error", err)
		if importDir != "" && count > 0 && a.OnAllowDir != nil {
			a.OnAllowDir(importDir)
		}
		a.emit("device-import-cancelled", map[string]interface{}{
			"serial": serial,
			"count":  count,
			"path":   importDir,
		})
		return importDir, nil
	}
	if err != nil {
		logger.Log.Error("device: import failed", "serial", serial, "error", err, "partialCount", count)
		a.emit("device-import-error", map[string]interface{}{
			"serial": serial,
			"error":  err.Error(),
			"count":  count,
			"path":   importDir,
		})
		// Still allow access to partial content
		if importDir != "" && count > 0 && a.OnAllowDir != nil {
			a.OnAllowDir(importDir)
		}
		return importDir, err
	}

	if a.OnAllowDir != nil {
		a.OnAllowDir(importDir)
	}
	a.emit("device-import-complete", map[string]interface{}{
		"serial": serial,
		"count":  count,
		"path":   importDir,
	})
	logger.Log.Info("device: import complete", "serial", serial, "files", count, "path", importDir)
	return importDir, nil
}

// openImageCapture is replaced in tests, which must not open programs.
var openImageCapture = device.OpenImageCapture

// OpenImageCapture opens Apple's Image Capture for an iPhone or camera on a Mac,
// whose photos the person copies there. It makes the imports folder first, so that
// it can be picked in Image Capture.
func (a *App) OpenImageCapture(serial string) (err error) {
	ctx, end, err := a.begin("opening Image Capture")
	if err != nil {
		return err
	}
	defer end(&err)
	dir, err := a.prepareImportsDir(serial)
	if err != nil {
		return err
	}
	if a.OnAllowDir != nil {
		a.OnAllowDir(dir)
	}
	logger.Log.Info("device: opening Image Capture", "serial", serial, "importsDir", dir)
	return openImageCapture(ctx)
}

// importFromDevice holds the imports folder in place while it imports. An error
// after CancelImport wraps errImportCancelled.
func (a *App) importFromDevice(ctx context.Context, serial string) (importDir string, count int, err error) {
	if !a.importsMu.TryLock() {
		return "", 0, errImportsBusy
	}
	defer a.importsMu.Unlock()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	state := &a.deviceImport
	state.mu.Lock()
	state.serial, state.cancel, state.cancelled = serial, cancel, false
	state.mu.Unlock()
	defer func() {
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.cancelled && err != nil {
			err = fmt.Errorf("%w: %w", errImportCancelled, err)
		}
		state.serial, state.cancel, state.cancelled = "", nil, false
	}()

	baseDir, err := a.prepareImportsDir(serial)
	if err != nil {
		return "", 0, err
	}
	layout, err := a.layout()
	if err != nil {
		return "", 0, err
	}
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	logger.Log.Info("device: starting import", "serial", serial, "baseDir", baseDir)
	return importDevice(ctx, serial, baseDir, layout.ImportStaging())
}

// CancelImport stops the running import from serial. Photos that are already
// imported stay. It is no error if there is none, as it may have just finished.
func (a *App) CancelImport(serial string) error {
	state := &a.deviceImport
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.cancel == nil || state.serial != serial {
		logger.Log.Debug("device: no import to cancel", "serial", serial, "running", state.serial)
		return nil
	}
	logger.Log.Info("device: cancel import requested", "serial", serial)
	state.cancelled = true
	state.cancel()
	return nil
}

// CheckDeviceDependencies checks for optional system packages needed for Linux
// device import. On macOS/Windows, returns an all-satisfied status.
func (a *App) CheckDeviceDependencies() device.DependencyStatus {
	logger.Log.Debug("device: checking dependencies")
	status := device.CheckDependencies()
	logger.Log.Info("device: dependency check complete",
		"distroFamily", status.DistroFamily,
		"gvfs", status.GVFSAvailable,
		"usbmuxd", status.UsbmuxdRunning,
		"gphoto2", status.Gphoto2Path,
		"missing", status.MissingPackages,
	)
	return status
}
