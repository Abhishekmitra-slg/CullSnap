//go:build windows

package imports

import (
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// LockFile takes the lock at path without waiting, and returns the function that
// releases it, or ErrBusy. The system also releases it if the process ends.
func LockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create the folder of the lock: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the lock: %w", err)
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return func() { _ = f.Close() }, nil // closing releases the lock
}

// SyncDir writes the names in a folder to the disk. NTFS keeps their order on one
// drive, but a copy and the original deleted after it can be on two.
func SyncDir(path string) (err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// Flushing needs write access, which os.Open does not ask for.
	folder, err := windows.CreateFile(name, windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return unlessUnsupported(path, err)
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(folder)) }()
	return unlessUnsupported(path, windows.FlushFileBuffers(folder))
}

// unlessUnsupported drops the errors of drives that cannot flush a folder, such as
// some network drives.
func unlessUnsupported(path string, err error) error {
	for _, unsupported := range []error{
		windows.ERROR_ACCESS_DENIED, windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED, windows.ERROR_INVALID_PARAMETER,
	} {
		if errors.Is(err, unsupported) {
			logger.Log.Debug("imports: this drive cannot flush a folder", "path", path, "error", err)
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("write the names in %s to the disk: %w", path, err)
	}
	return nil
}
