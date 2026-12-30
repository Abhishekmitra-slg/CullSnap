//go:build linux

package device

import (
	"context"
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"path/filepath"
)

// ImportFromDevice imports photos from a connected device on Linux.
func ImportFromDevice(ctx context.Context, serial, baseDir string) (string, int, error) {
	cleanSerial := SanitizeSerial(serial)
	importDir := filepath.Join(baseDir, cleanSerial)

	if err := validateDestDir(importDir, baseDir); err != nil {
		return "", 0, fmt.Errorf("device: security check failed: %w", err)
	}

	if err := os.MkdirAll(importDir, 0o700); err != nil {
		return "", 0, fmt.Errorf("device: failed to create import dir: %w", err)
	}

	dev, found := lookupDeviceBySerial(serial)
	if !found {
		logger.Log.Error("device: device not found in detector state", "serial", serial)
		return "", 0, fmt.Errorf("device not found — it may have been disconnected")
	}

	logger.Log.Info("device: starting Linux import",
		"serial", serial,
		"type", dev.Type,
		"mountPath", dev.MountPath,
		"importDir", importDir,
	)

	var count int
	var err error

	switch {
	case dev.MountPath != "" && (dev.Type == "iphone" || dev.Type == "android" || dev.Type == "camera"):
		uid := os.Getuid()
		if !validateGVFSPath(dev.MountPath, uid) {
			return "", 0, fmt.Errorf("device: GVFS mount path failed security validation: %s", dev.MountPath)
		}
		count, err = importDCIM(ctx, dev.MountPath, importDir)

	case dev.Type == "storage" && dev.MountPath != "":
		count, err = importDCIM(ctx, dev.MountPath, importDir)

	default:
		count, err = importFromGphoto2(ctx, importDir, nil)
	}

	if err != nil {
		logger.Log.Error("device: import failed",
			"serial", serial,
			"type", dev.Type,
			"error", err,
			"partialCount", count,
		)
		verifyNoPathTraversal(importDir)
		return importDir, count, err
	}

	removed := verifyNoPathTraversal(importDir)
	if removed > 0 {
		logger.Log.Warn("device: removed files that escaped import directory", "removed", removed)
	}

	finalCount := countFilesRecursive(importDir)
	logger.Log.Info("device: import finished",
		"serial", serial,
		"type", dev.Type,
		"fileCount", finalCount,
	)
	return importDir, finalCount, nil
}
