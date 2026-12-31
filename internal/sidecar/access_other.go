//go:build !darwin && !linux

package sidecar

// mayWrite leaves it to the rename: Windows refuses to replace a file that its
// access rights protect from deletion.
func mayWrite(string) bool { return true }
