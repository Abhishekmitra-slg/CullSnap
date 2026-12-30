//go:build darwin || linux

package sidecar

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// keepOwner gives the file that will replace old its owner and group. Only root
// can give a file to another user. Without the owner, the group has to stay and
// be allowed to write, so that the owner can still change the sidecar.
func keepOwner(tmp string, old fs.FileInfo) error {
	want, ok := old.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	info, err := os.Lstat(tmp)
	if err != nil {
		return fmt.Errorf("failed to inspect %s: %w", tmp, err)
	}
	have, ok := info.Sys().(*syscall.Stat_t)
	if !ok || (have.Uid == want.Uid && have.Gid == want.Gid) {
		return nil
	}
	if os.Lchown(tmp, int(want.Uid), int(want.Gid)) == nil {
		return nil
	}
	if have.Gid != want.Gid {
		if err := os.Lchown(tmp, -1, int(want.Gid)); err != nil {
			return fmt.Errorf("its group would change (%w): %w", err, ErrRefused)
		}
	}
	if have.Uid != want.Uid && old.Mode().Perm()&0o020 == 0 {
		return fmt.Errorf("its owner could no longer change it: %w", ErrRefused)
	}
	return nil
}

// linked reports whether the file has more than one name.
func linked(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && stat.Nlink > 1
}
