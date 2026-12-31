//go:build darwin || linux

package sidecar

import "golang.org/x/sys/unix"

// mayWrite asks the system, which also knows about owners, groups and access
// lists.
func mayWrite(path string) bool {
	err := unix.Access(path, unix.W_OK)
	if err != nil {
		logDebug("sidecar: not allowed to write", "path", path, "error", err)
	}
	return err == nil
}
