//go:build darwin

package device

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		// iPhone, camera, or unknown: the window shows how to use Image Capture and
		// does not start an import.
		err = errors.New("copy the photos of this device with Image Capture, then open their folder in CullSnap")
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

// OpenImageCapture opens Apple's Image Capture, where the person copies the photos
// of an iPhone or camera. CullSnap does not copy them itself: Image Capture has no
// supported way for another app to start or steer a transfer.
func OpenImageCapture(ctx context.Context) error {
	if out, err := exec.CommandContext(ctx, "open", "-a", "Image Capture").CombinedOutput(); err != nil {
		return fmt.Errorf("failed to open Image Capture: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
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
