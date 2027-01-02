//go:build !windows

package applock

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func try(file *os.File, alone bool) error {
	how := unix.LOCK_SH
	if alone {
		how = unix.LOCK_EX
	}
	err := unix.Flock(int(file.Fd()), how|unix.LOCK_NB) //nolint:gosec // G115: a file descriptor fits
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errBusy
	}
	return err
}
