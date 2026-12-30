package app

import (
	"context"
	"cullsnap/internal/device"
	"cullsnap/internal/logger"
	"fmt"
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

// ImportFromDevice imports photos from a connected device into the imports
// folder. Returns the import directory path. On partial failure the directory
// may still contain some imported files.
func (a *App) ImportFromDevice(serial string) (_ string, err error) {
	ctx, end, err := a.begin("device import")
	if err != nil {
		return "", err
	}
	defer end(&err)

	importDir, count, err := a.importFromDevice(ctx, serial)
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

// importFromDevice holds the imports folder in place while it imports.
func (a *App) importFromDevice(ctx context.Context, serial string) (string, int, error) {
	if !a.importsMu.TryLock() {
		return "", 0, errImportsBusy
	}
	defer a.importsMu.Unlock()

	baseDir, err := a.prepareImportsDir(serial)
	if err != nil {
		return "", 0, err
	}
	layout, err := a.layout()
	if err != nil {
		return "", 0, err
	}
	logger.Log.Info("device: starting import", "serial", serial, "baseDir", baseDir)
	return device.ImportFromDevice(ctx, serial, baseDir, layout.ImportStaging())
}

// CancelImport cancels an in-progress device import.
func (a *App) CancelImport(serial string) error {
	logger.Log.Info("device: cancel import requested", "serial", serial)
	return fmt.Errorf("import cancellation not yet implemented")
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
