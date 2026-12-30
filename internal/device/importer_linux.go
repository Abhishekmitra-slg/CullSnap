//go:build linux

package device

import (
	"context"
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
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
		count, err = importFromGphoto2(ctx, importDir)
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

func importFromGphoto2(ctx context.Context, destDir string) (int, error) {
	gphoto2Path, err := resolveSecureBinary("gphoto2")
	if err != nil {
		return 0, fmt.Errorf("gphoto2 not available: %w", err)
	}

	logger.Log.Info("device: importing via gphoto2", "binary", gphoto2Path, "destDir", destDir)

	importCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(importCtx, gphoto2Path, // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		"-P",
		"--folder", "/DCIM",
		"--filename", "%f.%C",
	)
	cmd.Dir = destDir

	output, err := cmd.CombinedOutput()
	if err != nil {
		logger.Log.Error("device: gphoto2 import failed",
			"error", err,
			"output", string(output),
		)
		count := countFilesRecursive(destDir)
		if count > 0 {
			return count, fmt.Errorf("device: gphoto2 partially completed (%d files): %w", count, err)
		}
		return 0, fmt.Errorf("device: gphoto2 import failed: %w", err)
	}

	count := countFilesRecursive(destDir)
	logger.Log.Info("device: gphoto2 import complete", "files", count)
	return count, nil
}
