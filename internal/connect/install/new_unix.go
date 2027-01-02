//go:build !windows

package install

import (
	"cullsnap/internal/paths"
	"fmt"
	"os"
	"path/filepath"
)

// New returns the command of this system. recordPath is the file in which
// CullSnap keeps what it installed.
func New(recordPath string) (Command, error) {
	place, err := paths.Command()
	if err != nil {
		return nil, fmt.Errorf("failed to find the folder for the command: %w", err)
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
	var others []string
	if !place.Redirected {
		others = []string{"/opt/homebrew/bin/cullsnap", "/usr/local/bin/cullsnap"}
	}
	appDir := os.Getenv("APPDIR")
	if resolved, err := filepath.EvalSymlinks(appDir); err == nil && appDir != "" {
		appDir = resolved
	}
	return newLink(place.Dir, executable, os.Getenv("APPIMAGE"), appDir, os.Getenv("PATH"), recordPath, others), nil
}
