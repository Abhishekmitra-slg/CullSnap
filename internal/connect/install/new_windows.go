//go:build windows

package install

import (
	"cullsnap/internal/paths"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The folder always holds its README, so that a build without the program
// still compiles.
//
//go:embed all:pipe
var carried embed.FS

// New returns the command of this system. recordPath is the file in which
// CullSnap keeps what it installed.
func New(recordPath string) (Command, error) {
	place, err := paths.Command()
	if err != nil {
		return nil, fmt.Errorf("failed to find the folder for the command: %w", err)
	}
	content, err := carried.ReadFile("pipe/cullsnap.exe")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("failed to read the command the app carries: %w", err)
	}
	command := &program{
		path:    filepath.Join(place.Dir, "cullsnap.exe"),
		content: content,
		record:  recordFile(recordPath),
	}
	if !place.Redirected {
		command.userDir = registryPath{key: "Environment", changed: tellPrograms}
	}
	return command, nil
}

// registryPath is the person's own Path value.
type registryPath struct {
	key     string // below HKEY_CURRENT_USER; tests use their own
	changed func()
}

// Read implements userPath.
func (r registryPath) Read() (value string, expand bool, err error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, r.key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read Path: %w", err)
	}
	defer func() { err = errors.Join(err, key.Close()) }()
	value, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read Path: %w", err)
	}
	return value, kind == registry.EXPAND_SZ, nil
}

// Write implements userPath.
func (r registryPath) Write(value string, expand bool) (err error) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, r.key, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("failed to change Path: %w", err)
	}
	defer func() { err = errors.Join(err, key.Close()) }()
	set := key.SetStringValue
	if expand {
		set = key.SetExpandStringValue
	}
	if err := set("Path", value); err != nil {
		return fmt.Errorf("failed to change Path: %w", err)
	}
	r.changed()
	return nil
}

// tellPrograms announces the change, so that a terminal opened from now on has
// it. A program that does not answer is not waited for long.
func tellPrograms() {
	const (
		broadcast     = 0xffff // HWND_BROADCAST
		settingChange = 0x001a // WM_SETTINGCHANGE
		abortIfHung   = 0x0002
	)
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	send := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
	// The answer does not matter: without it the change shows after signing in again.
	_, _, _ = send.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 1000, 0) // #nosec G103 -- the call takes a pointer to a string
}
