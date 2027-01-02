//go:build !windows

package pipe

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

// appPath is the app itself: `cullsnap` is a link to it.
func appPath(string) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("failed to find the app: %w", err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("failed to find the app: %w", err)
	}
	appDir := os.Getenv("APPDIR")
	if resolved, err := filepath.EvalSymlinks(appDir); err == nil && appDir != "" {
		appDir = resolved
	}
	return Lasting(executable, os.Getenv("APPIMAGE"), appDir), nil
}

// detach keeps the app out of the terminal's session, so closing the terminal
// does not close it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// columns is the width of the terminal that file is, or 0.
func columns(file *os.File) int {
	var size struct{ rows, cols, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&size))) // #nosec G103 -- the system fills the struct
	if errno != 0 {
		return 0
	}
	return int(size.cols)
}
