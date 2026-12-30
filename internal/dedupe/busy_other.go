//go:build !windows

package dedupe

// isBusyError is always false: other systems let a program replace or delete a file
// that is open elsewhere.
func isBusyError(error) bool {
	return false
}
