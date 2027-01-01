//go:build !windows

package find

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// safe refuses a program that another user could change: one that is not the
// person's or the system's, that everyone can write to, or that lies below a
// folder where everyone can replace files. Groups are left alone, because
// Homebrew's folders are writable by the administrators, who can change anything
// anyway.
func safe(path string, info fs.FileInfo) error {
	if owner, ok := info.Sys().(*syscall.Stat_t); ok && owner.Uid != 0 && int(owner.Uid) != os.Getuid() {
		return fmt.Errorf("%w: it belongs to someone else", ErrUnsafe)
	}
	if info.Mode().Perm()&0o002 != 0 {
		return ErrUnsafe
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		folder, err := os.Stat(dir)
		if err != nil {
			return fmt.Errorf("failed to check %s: %w", dir, err)
		}
		// In a sticky folder, such as /tmp, only the owner can replace a file.
		if folder.Mode().Perm()&0o002 != 0 && folder.Mode()&fs.ModeSticky == 0 {
			return ErrUnsafe
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}
