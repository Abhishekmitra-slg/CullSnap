//go:build !darwin && !linux

package sidecar

// copyAttributes does nothing: other systems have no Finder tags, and Windows
// gives the new file the access rights of its folder.
func copyAttributes(_, _ string) {}
