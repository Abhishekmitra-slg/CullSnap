package app

import (
	"cullsnap/internal/device"
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"path/filepath"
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

// ImportFromDevice imports photos from a connected device via Image Capture.
// Returns the import directory path. On partial failure the directory may
// still contain some imported files.
func (a *App) ImportFromDevice(serial string) (_ string, err error) {
	ctx, end, err := a.begin("device import")
	if err != nil {
		return "", err
	}
	defer end(&err)
	baseDir := filepath.Join(a.config().CacheDir, "imports")
	logger.Log.Info("device: starting import", "serial", serial, "baseDir", baseDir)

	importDir, count, err := device.ImportFromDevice(ctx, serial, baseDir)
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

// CancelImport cancels an in-progress device import.
func (a *App) CancelImport(serial string) error {
	logger.Log.Info("device: cancel import requested", "serial", serial)
	return fmt.Errorf("import cancellation not yet implemented")
}

// ImportStats holds disk usage information for the device import cache.
type ImportStats struct {
	TotalBytes  int64             `json:"totalBytes"`
	DeviceStats map[string]int64  `json:"deviceStats"` // serial -> bytes
	DevicePaths map[string]string `json:"devicePaths"` // serial -> import folder
}

// GetImportStats returns disk usage statistics for the device import cache.
func (a *App) GetImportStats() (_ ImportStats, err error) {
	_, end, err := a.begin("import usage")
	if err != nil {
		return ImportStats{}, err
	}
	defer end(&err)
	importDir := filepath.Join(a.config().CacheDir, "imports")
	stats := ImportStats{
		DeviceStats: make(map[string]int64),
		DevicePaths: make(map[string]string),
	}

	entries, err := os.ReadDir(importDir)
	if err != nil {
		if os.IsNotExist(err) {
			logger.Log.Debug("device: import dir does not exist, returning empty stats")
			return stats, nil
		}
		logger.Log.Error("device: failed to read import dir", "error", err)
		return stats, fmt.Errorf("failed to read import directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		deviceDir := filepath.Join(importDir, entry.Name())
		var deviceTotal int64
		walkErr := filepath.Walk(deviceDir, func(_ string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !info.IsDir() {
				deviceTotal += info.Size()
			}
			return nil
		})
		if walkErr != nil {
			logger.Log.Error("device: failed to walk device import dir", "dir", deviceDir, "error", walkErr)
			continue
		}
		stats.DeviceStats[entry.Name()] = deviceTotal
		stats.DevicePaths[entry.Name()] = deviceDir
		stats.TotalBytes += deviceTotal
	}

	logger.Log.Debug("device: import stats", "totalBytes", stats.TotalBytes, "devices", len(stats.DeviceStats))
	return stats, nil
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
