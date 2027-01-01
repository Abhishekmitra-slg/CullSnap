//go:build !windows

package filemove

// isBusyError is false: other systems let an open file be replaced or deleted.
func isBusyError(error) bool {
	return false
}
