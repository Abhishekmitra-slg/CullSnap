//go:build darwin

package device

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ImportFromDevice imports photos from a connected device on macOS.
// It determines the import strategy based on the device's type and mount path.
func ImportFromDevice(ctx context.Context, serial, baseDir, stagingDir string) (string, int, error) {
	cleanSerial := SanitizeSerial(serial)
	importDir := filepath.Join(baseDir, cleanSerial)

	if err := validateDestDir(importDir, baseDir); err != nil {
		return "", 0, fmt.Errorf("device: security check failed: %w", err)
	}

	dev, found := findDevice(serial)
	if err := checkNotOnDevice(dev, baseDir); err != nil {
		return "", 0, err
	}

	if err := os.MkdirAll(importDir, 0o700); err != nil {
		return "", 0, fmt.Errorf("device: failed to create import dir: %w", err)
	}

	logger.Log.Info("device: starting macOS import",
		"serial", serial,
		"type", dev.Type,
		"mountPath", dev.MountPath,
		"found", found,
		"importDir", importDir,
	)

	var count int
	var err error

	switch {
	case dev.Type == "storage" && dev.MountPath != "":
		// Mass storage / SD card: direct file copy from volume
		count, err = importDCIM(ctx, dev.MountPath, importDir)

	case dev.Type == "android":
		// Android: needs gphoto2, else show Image Capture guidance
		if _, lookupErr := resolveSecureBinary("gphoto2"); lookupErr != nil {
			logger.Log.Warn("device: gphoto2 not available, suggesting PTP mode", "error", lookupErr)
			return "", 0, fmt.Errorf("to import from Android: switch USB mode to 'Photo Transfer (PTP)' on your phone, or install gphoto2 (brew install gphoto2)")
		}
		count, err = importFromGphoto2(ctx, importDir, stagingDir, releaseCamera)

	default:
		// iPhone, camera, or unknown: use Image Capture
		count, err = importFromImageCapture(ctx, serial, importDir)
	}

	if err != nil {
		logger.Log.Error("device: import failed",
			"serial", serial,
			"type", dev.Type,
			"error", err,
			"partialCount", count,
		)
		reportLinksLeavingFolder(importDir)
		return importDir, count, err
	}

	reportLinksLeavingFolder(importDir)

	finalCount := countFilesRecursive(importDir)
	logger.Log.Info("device: import finished",
		"serial", serial,
		"type", dev.Type,
		"fileCount", finalCount,
	)
	return importDir, finalCount, nil
}

// imageCaptureScript gets the folder as an argument: a quote in a folder name
// that is part of the source would break the script, or change what it does.
const imageCaptureScript = `on run argv
	set importFolder to POSIX file (item 1 of argv) as alias
	tell application "Image Capture"
		activate
		set targetFolder to importFolder
	end tell
end run`

// imageCaptureArgs returns the osascript arguments for an import into importDir.
func imageCaptureArgs(importDir string) []string {
	return []string{"-e", imageCaptureScript, importDir}
}

// importFromImageCapture uses osascript to drive Image Capture for PTP devices.
func importFromImageCapture(ctx context.Context, serial, importDir string) (int, error) {
	logger.Log.Info("device: starting Image Capture import",
		"serial", serial,
		"importDir", importDir,
	)

	cmd := exec.CommandContext(ctx, "osascript", imageCaptureArgs(importDir)...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return countFiles(importDir), fmt.Errorf("device: import cancelled: %w", ctx.Err())
	}
	if err != nil {
		logger.Log.Error("device: Image Capture import failed",
			"error", err,
			"output", string(out),
		)
		return countFiles(importDir), fmt.Errorf(
			"automatic import failed. You can import manually: " +
				"Open Image Capture from Spotlight, select your device, " +
				"drag photos to a folder, then open that folder in CullSnap")
	}

	count := countFiles(importDir)
	logger.Log.Info("device: Image Capture import complete", "serial", serial, "files", count)
	return count, nil
}

// releaseCamera stops the macOS services that claim every camera as soon as it is
// connected. macOS starts them again when needed, so this is repeated before each
// use of the device.
func releaseCamera(ctx context.Context) {
	killCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, service := range []string{"PTPCamera", "ptpcamerad"} {
		// An error means that the service is not running.
		_ = hiddenexec.CommandContext(killCtx, "killall", service).Run()
	}
}
