//go:build !darwin && !linux

package sidecar

import "io/fs"

// keepOwner does nothing: Windows has no group to keep.
func keepOwner(string, fs.FileInfo) error { return nil }

// linked is not known here: Windows reports no link count without opening the
// file, so a sidecar with several names is split.
func linked(fs.FileInfo) bool { return false }
