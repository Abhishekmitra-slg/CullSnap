//go:build windows

package device

import (
	"bufio"
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// importScript is the PowerShell script that imports photos from a phone or
// camera via MTP/PTP using the Windows Shell.Application COM object. It reads
// importParams as JSON from stdin and reports progress as NDJSON on stdout.
//
// Photos are irreplaceable and may be deleted from the device after an import,
// so the script never overwrites a file, never guesses between two devices, and
// counts every photo it could not copy. Each photo is copied to a staging folder
// first, because the shell chooses the final name and may still be writing.
//
// Security: this script is a compile-time constant and is never modified at runtime.
// Parameters are passed via stdin JSON, never interpolated into the script text.
// Folder names come from the device and are checked before they are used in a path.
const importScript = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

# Windows PowerShell would decode stdin with the legacy OEM code page.
$stdin = [System.IO.StreamReader]::new([Console]::OpenStandardInput(), [System.Text.Encoding]::UTF8)
$params = $stdin.ReadToEnd() | ConvertFrom-Json
$destDir = $params.destDir
$stagingDir = $params.stagingDir

function Emit($fields) { [Console]::Out.WriteLine((ConvertTo-Json -Compress $fields)) }

function Fail($code, $message) {
    Emit @{ type = 'error'; code = $code; message = $message }
    exit 1
}

function Test-SafeName($name) {
    if (-not $name -or $name -match '^\.+$' -or $name -match '[. ]$') { return $false }
    if ($name.IndexOfAny([System.IO.Path]::GetInvalidFileNameChars()) -ge 0) { return $false }
    return $name -notmatch '^(CON|PRN|AUX|NUL|COM\d|LPT\d)(\.|$)'
}

$shell = New-Object -ComObject Shell.Application

# The shell path of a portable device contains its instance ID, with # for \.
# Fall back to the name only for items whose path does not identify them.
$items = @($shell.Namespace(0x11).Items())
$found = @($items | Where-Object {
    $params.deviceKey -and ([string]$_.Path).IndexOf($params.deviceKey, [System.StringComparison]::OrdinalIgnoreCase) -ge 0
})
if ($found.Count -eq 0) {
    $found = @($items | Where-Object {
        $_.Name -eq $params.deviceName -and ([string]$_.Path) -notmatch 'usb#vid_'
    })
}
if ($found.Count -eq 0) {
    Fail 'no_device' "Device '$($params.deviceName)' not found. Connect it via USB and try again."
}
if ($found.Count -gt 1) {
    Fail 'ambiguous_device' "More than one device is named '$($params.deviceName)'. Disconnect the others and try again."
}
$device = $found[0]

# A device can have several storages (internal, SD card), each with a DCIM folder.
$dcimFolders = @()
foreach ($storage in $device.GetFolder.Items()) {
    $storageFolder = $storage.GetFolder
    if (-not $storageFolder) { continue }
    foreach ($child in $storageFolder.Items()) {
        if ($child.Name -eq 'DCIM' -and $child.IsFolder) { $dcimFolders += $child.GetFolder }
    }
}
if ($dcimFolders.Count -eq 0) {
    Fail 'not_trusted' 'Cannot access device storage. Ensure the device is unlocked and has granted file access, then try again.'
}

$photos = [System.Collections.ArrayList]::new()
$failed = 0

function Find-Photos($folder, $relative, $depth) {
    foreach ($item in $folder.Items()) {
        # The shell also reports archives as folders.
        if ($item.IsFolder -and $item.Name -notmatch '\.(zip|cab|7z|rar|tar|gz)$') {
            if ($depth -ge 8 -or -not (Test-SafeName $item.Name)) {
                $script:failed++
                Emit @{ type = 'copy_failed'; name = $item.Name; message = 'Folder skipped: unsafe name or nested too deeply' }
                continue
            }
            Find-Photos $item.GetFolder ([System.IO.Path]::Combine($relative, $item.Name)) ($depth + 1)
            continue
        }
        [void]$photos.Add([pscustomobject]@{ Item = $item; Folder = $relative })
        if ($photos.Count -gt $params.maxFiles) {
            Fail 'too_many' "Too many files on device (limit is $($params.maxFiles))."
        }
    }
}

foreach ($dcimFolder in $dcimFolders) { Find-Photos $dcimFolder '' 0 }
Emit @{ type = 'enumerate_done'; total = $photos.Count; device = $device.Name }

$staging = $shell.Namespace($stagingDir)

# Wait-Copy returns the staged file once nothing writes to it any more, or
# nothing if there is none. The caller must check whether it is complete.
function Wait-Copy($size) {
    $waited = 0
    $lastLength = -1
    $unchanged = 0
    while ($true) {
        $file = Get-ChildItem -LiteralPath $stagingDir -File -Force | Select-Object -First 1
        if (-not $file) {
            if ($waited -ge 30) { return }
            $waited++
        } else {
            $length = $file.Length
            $locked = $true
            try {
                $stream = [System.IO.File]::Open($file.FullName, 'Open', 'Read', 'None')
                $length = $stream.Length
                $stream.Dispose()
                $locked = $false
            } catch [System.IO.IOException] { }

            if ($length -ne $lastLength) { $lastLength = $length; $unchanged = 0 } else { $unchanged++ }
            if (-not $locked -and ($length -eq $size -or $unchanged -ge 10)) { $file.Refresh(); return $file }
            if ($unchanged -ge 6000) { return }
        }
        Start-Sleep -Milliseconds 100
    }
}

# Save-Photo returns 'copied', 'unverified' or 'skip', or throws. 'unverified'
# means the photo was saved, but its size does not prove that it is complete.
function Save-Photo($item, $relative) {
    $name = [string]$item.ExtendedProperty('System.FileName') # Name may lack the extension
    if (-not $name) { $name = $item.Name }
    $size = $item.ExtendedProperty('System.Size')
    if ($null -eq $size) { $size = -1 }
    $modified = $item.ModifyDate
    if ($modified -isnot [datetime] -or $modified.Year -lt 1980) { $modified = $null }
    $targetDir = [System.IO.Path]::Combine($destDir, $relative)

    # Same name, size and time: imported before. Anything less certain is copied
    # and compared by content, since cameras reuse names such as IMG_0001.
    if ($size -gt 0 -and $modified -and (Test-SafeName $name)) {
        $existing = [System.IO.FileInfo]::new([System.IO.Path]::Combine($targetDir, $name))
        if ($existing.Exists -and $existing.Length -eq $size -and
            [Math]::Abs(($existing.LastWriteTime - $modified).TotalSeconds) -lt 2) { return 'skip' }
    }

    Get-ChildItem -LiteralPath $stagingDir -Force | Remove-Item -Recurse -Force
    $staging.CopyHere($item, 0x0414)
    $file = Wait-Copy $size
    if (-not $file -or ($file.Length -eq 0 -and $size -ne 0)) { throw 'The device did not deliver the file' }
    $outcome = 'copied'
    if ($file.Length -ne $size) {
        # iPhones may convert a photo on transfer, which changes its size. From
        # any other device, a different size means that the copy was cut short.
        if ($size -ge 0 -and -not $params.convertsPhotos) {
            throw "The copy is incomplete ($($file.Length) of $size bytes)"
        }
        $outcome = 'unverified'
    }

    [void][System.IO.Directory]::CreateDirectory($targetDir)
    $base = [System.IO.Path]::GetFileNameWithoutExtension($file.Name)
    $target = [System.IO.Path]::Combine($targetDir, $file.Name)
    $number = 1
    $hash = $null
    while (Test-Path -LiteralPath $target) {
        $existing = Get-Item -LiteralPath $target -Force
        if ($existing.Length -eq $file.Length) {
            if (-not $hash) { $hash = (Get-FileHash -LiteralPath $file.FullName).Hash }
            if ((Get-FileHash -LiteralPath $target).Hash -eq $hash) {
                # A second transfer with the same content also settles 'unverified'.
                if ($modified) { $existing.LastWriteTime = $modified }
                return 'skip'
            }
        }
        $number++
        $target = [System.IO.Path]::Combine($targetDir, "$base ($number)$($file.Extension)")
    }
    [System.IO.File]::Move($file.FullName, $target) # fails rather than overwrites
    if ($modified) { [System.IO.File]::SetLastWriteTime($target, $modified) }
    return $outcome
}

$done = 0
$unverified = 0
$failuresInARow = 0
foreach ($photo in $photos) {
    $done++
    try {
        $outcome = Save-Photo $photo.Item $photo.Folder
        if ($outcome -eq 'unverified') { $unverified++ }
        $failuresInARow = 0
        Emit @{ type = $outcome; name = $photo.Item.Name; progress = $done; total = $photos.Count }
    } catch {
        $failed++
        $failuresInARow++
        Emit @{ type = 'copy_error'; name = $photo.Item.Name; message = $_.Exception.Message }
        if ($failuresInARow -ge 5) {
            Fail 'device_lost' 'The device stopped responding. Reconnect and unlock it, then import again to get the remaining photos.'
        }
    }
}

Emit @{ type = 'complete'; copied = $photos.Count; total = $photos.Count; failed = $failed; unverified = $unverified }
`

// importParams is the JSON that importScript reads from stdin.
type importParams struct {
	DestDir    string `json:"destDir"`
	StagingDir string `json:"stagingDir"`
	DeviceName string `json:"deviceName"`
	DeviceKey  string `json:"deviceKey"`
	MaxFiles   int    `json:"maxFiles"`

	// ConvertsPhotos allows for copies whose size differs from the reported one.
	ConvertsPhotos bool `json:"convertsPhotos"`
}

// ImportFromDevice imports photos from a connected device via MTP or direct copy
// on Windows. For mass storage devices (SD cards, USB drives), it copies files
// directly. For MTP devices (phones, cameras), it uses a PowerShell script with
// the Shell.Application COM object.
//
// Returns the import directory path, count of imported files, and any error.
//
// Security:
//   - serial is sanitized via SanitizeSerial before use in path construction
//   - importDir is validated to be strictly under baseDir via validateDestDir
//   - PowerShell script is a compile-time constant, parameters passed via stdin JSON
//   - Post-copy path traversal verification removes any files that escape the root
func ImportFromDevice(ctx context.Context, serial, baseDir string) (string, int, error) {
	cleanSerial := SanitizeSerial(serial)
	importDir := filepath.Join(baseDir, cleanSerial)

	if err := validateDestDir(importDir, baseDir); err != nil {
		return "", 0, fmt.Errorf("device: security check failed: %w", err)
	}

	if err := os.MkdirAll(importDir, 0o700); err != nil {
		return "", 0, fmt.Errorf("device: failed to create import dir: %w", err)
	}

	// Look up device in detector state for type and mount path.
	dev, found := lookupDeviceBySerial(serial)
	if !found || dev.Name == "" {
		return "", 0, fmt.Errorf("device: device with serial %q not found in detector state — reconnect and try again", serial)
	}

	logger.Log.Info("device: starting Windows import",
		"serial", serial,
		"type", dev.Type,
		"mountPath", dev.MountPath,
		"importDir", importDir,
	)

	// Mass storage: direct file copy (no Shell.Application needed).
	if dev.Type == "storage" && dev.MountPath != "" {
		count, err := importFromDrive(ctx, dev.MountPath, importDir)
		if err != nil {
			verifyNoPathTraversal(importDir)
			return importDir, count, err
		}
		removed := verifyNoPathTraversal(importDir)
		if removed > 0 {
			logger.Log.Warn("device: removed files that escaped import directory", "removed", removed)
		}
		return importDir, count, nil
	}

	// MTP/PTP devices: Shell.Application via PowerShell.
	return importFromPortable(ctx, importScript, dev, importDir)
}

// importFromPortable runs script (importScript, except in tests) for a phone or
// camera and turns its progress events into a result. If some photos could not
// be copied it returns the partial result together with an error, so that nobody
// clears the device believing that everything was imported.
func importFromPortable(ctx context.Context, script string, dev Device, importDir string) (string, int, error) {
	// Staging lives outside importDir so an interrupted import leaves no
	// half-written photo among the imported ones.
	stagingDir, err := os.MkdirTemp("", "cullsnap-import-")
	if err != nil {
		return "", 0, fmt.Errorf("device: failed to create staging dir: %w", err)
	}
	defer func() {
		if rmErr := os.RemoveAll(stagingDir); rmErr != nil {
			logger.Log.Warn("device: failed to remove staging dir", "dir", stagingDir, "error", rmErr)
		}
	}()

	paramsJSON, err := json.Marshal(importParams{
		DestDir:    importDir,
		StagingDir: stagingDir,
		DeviceName: dev.Name,
		DeviceKey:  shellDeviceKey(dev.instanceID),
		MaxFiles:   maxFileCount,

		ConvertsPhotos: dev.Type == "iphone",
	})
	if err != nil {
		return "", 0, fmt.Errorf("device: failed to marshal import params: %w", err)
	}

	// Execute via runPowerShellWithStdin which uses the hardened execPowerShell
	// helper (hardcoded powershellExe constant, no variable executable path).
	stdout, stderr, runErr := runPowerShellWithStdin(ctx, script, paramsJSON)

	// Parse NDJSON progress lines from the buffered stdout.
	var (
		lastErr    error
		enumerated bool
		completed  bool
		failed     int
		unverified int
	)

	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		ev, parseErr := parseProgressLine(line)
		if parseErr != nil {
			logger.Log.Debug("device: skipping unparseable progress line",
				"line", string(line),
				"error", parseErr,
			)
			continue
		}

		switch ev.Type {
		case "enumerate_done":
			enumerated = true
			logger.Log.Info("device: enumeration complete",
				"device", ev.Device,
				"totalFiles", ev.Total,
			)

		case "copied":
			logger.Log.Debug("device: copied file",
				"name", ev.Name,
				"progress", ev.Progress,
				"total", ev.Total,
			)

		case "unverified":
			logger.Log.Warn("device: copied file has an unexpected size",
				"name", ev.Name,
				"progress", ev.Progress,
				"total", ev.Total,
			)

		case "skip":
			logger.Log.Debug("device: skipped existing file",
				"name", ev.Name,
				"progress", ev.Progress,
				"total", ev.Total,
			)

		case "copy_failed":
			logger.Log.Warn("device: file copy failed",
				"name", ev.Name,
				"message", ev.Message,
			)

		case "copy_error":
			logger.Log.Warn("device: file copy error",
				"name", ev.Name,
				"message", ev.Message,
			)

		case "error":
			lastErr = fmt.Errorf("device: %s", userFriendlyError(ev))
			logger.Log.Error("device: script reported error",
				"code", ev.Code,
				"message", ev.Message,
			)

		case "complete":
			completed = true
			failed = ev.Failed
			unverified = ev.Unverified
			logger.Log.Info("device: import complete",
				"copied", ev.Copied,
				"total", ev.Total,
				"failed", ev.Failed,
				"unverified", ev.Unverified,
			)

		default:
			logger.Log.Debug("device: unknown progress event type",
				"type", ev.Type,
				"line", string(line),
			)
		}
	}

	if scanErr := scanner.Err(); scanErr != nil {
		logger.Log.Error("device: scanner error reading stdout", "error", scanErr)
	}

	// Handle PowerShell execution error.
	if runErr != nil && lastErr == nil {
		stderrOut := bytes.TrimSpace(stderr)
		logger.Log.Error("device: PowerShell process exited with error",
			"error", runErr,
			"stderr", string(stderrOut),
		)
		// If we got some files before the error, return a partial result.
		importedCount := countFilesRecursive(importDir)
		if importedCount > 0 {
			logger.Log.Warn("device: partial import — returning files copied before error",
				"importedCount", importedCount,
			)
			verifyNoPathTraversal(importDir)
			return importDir, importedCount, fmt.Errorf("device: import partially completed (%d files) before error: %w", importedCount, runErr)
		}
		return "", 0, fmt.Errorf("device: PowerShell import failed: %w", runErr)
	}

	if lastErr != nil {
		if !enumerated {
			return "", 0, lastErr
		}
		// Copying had started: keep what was imported before the error.
		verifyNoPathTraversal(importDir)
		return importDir, countFilesRecursive(importDir), lastErr
	}

	// Post-copy security check: remove any files that escape the import directory.
	removed := verifyNoPathTraversal(importDir)
	if removed > 0 {
		logger.Log.Warn("device: removed files that escaped import directory",
			"removed", removed,
		)
	}

	finalCount := countFilesRecursive(importDir)
	switch {
	case !completed:
		// The script exits with an error if it stops early, so this is a safeguard.
		return importDir, finalCount, errors.New("device: import ended early — do not delete photos from the device, and try again")
	case failed > 0:
		return importDir, finalCount, fmt.Errorf("device: %d files or folders on the device could not be imported — do not delete photos from it, and try again", failed)
	case unverified > 0:
		return importDir, finalCount, fmt.Errorf("device: %d photos were imported but may be incomplete, because their size differs from what the device reported — import again to verify them, and do not delete the originals before that", unverified)
	}
	logger.Log.Info("device: import finished successfully",
		"device", dev.Name,
		"importDir", importDir,
		"fileCount", finalCount,
	)

	return importDir, finalCount, nil
}

// shellDeviceKey returns the part of a portable device's shell path that
// identifies it: the instance ID with backslashes replaced by "#". The closing "#"
// keeps one ID from matching a longer one that starts the same.
func shellDeviceKey(instanceID string) string {
	if instanceID == "" {
		return ""
	}
	return strings.ReplaceAll(instanceID, `\`, "#") + "#"
}

// userFriendlyError maps PowerShell error codes to user-friendly messages.
func userFriendlyError(evt ProgressEvent) string {
	switch evt.Code {
	case "no_device":
		return "Device not found. Connect your device via USB and try again."
	case "not_trusted":
		return "Cannot access device storage. Ensure the device is unlocked and has granted file access, then try again."
	case "no_dcim":
		return "No photos found on device."
	default:
		return evt.Message
	}
}

// importFromDrive copies files from a mounted removable drive's DCIM folder.
func importFromDrive(ctx context.Context, drivePath, destDir string) (int, error) {
	dcimPath := filepath.Join(drivePath, string(filepath.Separator), "DCIM")
	if _, err := os.Stat(dcimPath); os.IsNotExist(err) {
		logger.Log.Info("device: no DCIM folder on drive", "path", drivePath)
		return 0, nil
	}

	total := countFilesRecursive(dcimPath)
	logger.Log.Info("device: drive DCIM enumeration complete", "total", total)
	if total > maxFileCount {
		return 0, fmt.Errorf("device: too many files (%d, limit is %d)", total, maxFileCount)
	}

	copied := 0
	err := filepath.Walk(dcimPath, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if info.IsDir() {
			return nil
		}

		relPath, relErr := filepath.Rel(dcimPath, path)
		if relErr != nil {
			return nil
		}

		destPath := filepath.Join(destDir, relPath)

		if existingInfo, statErr := os.Stat(destPath); statErr == nil {
			if existingInfo.Size() == info.Size() {
				copied++
				return nil
			}
		}

		if mkdirErr := os.MkdirAll(filepath.Dir(destPath), 0o700); mkdirErr != nil {
			return nil
		}

		if cpErr := copyFile(path, destPath); cpErr != nil {
			logger.Log.Warn("device: failed to copy file", "name", info.Name(), "error", cpErr)
			return nil
		}

		copied++
		if copied%100 == 0 {
			logger.Log.Debug("device: drive copy progress", "copied", copied, "total", total)
		}
		return nil
	})

	return copied, err
}
