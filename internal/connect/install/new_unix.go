//go:build !windows

package install

import (
	"fmt"
	"os"
	"path/filepath"
)

// New returns the command of this system. recordPath is the file in which
// CullSnap keeps what it installed.
func New(recordPath string) (Command, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to find the home folder: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to find the app: %w", err)
	}
	// The app itself, not a link it was started through.
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return nil, fmt.Errorf("failed to find the app: %w", err)
	}
	return newLink(home, executable, os.Getenv("APPIMAGE"), os.Getenv("PATH"), recordPath), nil
}
