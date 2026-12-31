//go:build darwin || linux

package sidecar

import (
	"errors"
	"strings"

	"golang.org/x/sys/unix"
)

// copyAttributes copies the extended attributes of one file to another. What the
// system does not let a program set is skipped: it must not stop a rating.
func copyAttributes(from, to string) {
	size, err := unix.Llistxattr(from, nil)
	if err != nil || size == 0 {
		if err != nil && !errors.Is(err, unix.ENOTSUP) {
			logDebug("sidecar: attributes not listed", "path", from, "error", err)
		}
		return
	}
	names := make([]byte, size)
	if size, err = unix.Llistxattr(from, names); err != nil {
		logDebug("sidecar: attributes not listed", "path", from, "error", err)
		return
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(names[:size]), "\x00"), "\x00") {
		if err := copyAttribute(from, to, name); err != nil {
			logDebug("sidecar: attribute not kept", "path", from, "name", name, "error", err)
		}
	}
}

func copyAttribute(from, to, name string) error {
	size, err := unix.Lgetxattr(from, name, nil)
	if err != nil {
		return err
	}
	value := make([]byte, size)
	if size > 0 {
		if size, err = unix.Lgetxattr(from, name, value); err != nil {
			return err
		}
	}
	return unix.Lsetxattr(to, name, value[:size], 0)
}
