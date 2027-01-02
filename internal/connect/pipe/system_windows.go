//go:build windows

package pipe

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// appPath is where the app said at its last start that it is.
func appPath(configDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(configDir, Folder, appFile))
	if err != nil {
		return "", fmt.Errorf("CullSnap has not said where it is: %w", err)
	}
	path := string(data)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return "", errors.New("what CullSnap noted is not a program")
	}
	info, err := os.Stat(path) // #nosec G703 -- noted by the app in a folder only this user can write
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("there is no program at %s any more", path)
	}
	return path, nil
}

// detach keeps a Ctrl+C in the terminal from reaching the app.
func detach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
}

// columns is the width of the console that file is, or 0.
func columns(file *os.File) int {
	type coord struct{ x, y int16 }
	var info struct {
		size, cursor coord
		attributes   uint16
		window       struct{ left, top, right, bottom int16 }
		largest      coord
	}
	get := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleScreenBufferInfo")
	if ok, _, _ := get.Call(file.Fd(), uintptr(unsafe.Pointer(&info))); ok == 0 { // #nosec G103 -- the system fills the struct
		return 0
	}
	return int(info.window.right-info.window.left) + 1
}
