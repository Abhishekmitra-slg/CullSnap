//go:build !windows

package pipe

import (
	"fmt"
	"os"
	"syscall"
)

// checkFolder makes sure that the socket lies in a folder of this user that
// nobody else can enter. The address of a CullSnap that crashed can point into
// the temporary folder, where another user can make that folder again and wait
// for the secret.
func checkFolder(dir string) error { return checkFolderOf(dir, os.Getuid()) }

func checkFolderOf(dir string, uid int) error {
	info, err := os.Lstat(dir) // #nosec G703 -- checking this path is the point
	if err != nil {
		return fmt.Errorf("failed to check %s: %w", dir, err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(stat.Uid) != uid || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s is not a folder that only this user can enter", dir)
	}
	return nil
}
