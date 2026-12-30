//go:build windows

package filemove

import (
	"errors"
	"syscall"
)

// errSharingViolation is ERROR_SHARING_VIOLATION, which syscall does not define.
const errSharingViolation = syscall.Errno(32)

// isBusyError reports whether another program may have the file open. Windows uses
// "access denied" both for that and for missing permissions, so retries need a limit.
func isBusyError(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, errSharingViolation)
}
