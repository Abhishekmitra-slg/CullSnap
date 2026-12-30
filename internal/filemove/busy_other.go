//go:build !windows

package filemove

// isBusyError is always false: other systems let a program replace or delete a file
// that is open elsewhere.
func isBusyError(error) bool {
	return false
}
