package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// CommandPlace is where the `cullsnap` command of this user belongs.
type CommandPlace struct {
	Dir string
	// Redirected is set when CULLSNAP_DATA_DIR moved the data: a test or a
	// development build then leaves everything of the person's own alone.
	Redirected bool
}

// Command returns the place of the command. It creates nothing.
func Command() (CommandPlace, error) {
	if os.Getenv(DataDirEnv) != "" {
		layout, err := Resolve()
		if err != nil {
			return CommandPlace{}, err
		}
		return CommandPlace{Dir: filepath.Join(filepath.Dir(layout.Config), "bin"), Redirected: true}, nil
	}
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(local) {
			return CommandPlace{}, errors.New("failed to find the folder for programs: LOCALAPPDATA is not set")
		}
		return CommandPlace{Dir: filepath.Join(local, appName, "bin")}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return CommandPlace{}, fmt.Errorf("find home folder: %w", err)
	}
	return CommandPlace{Dir: filepath.Join(home, ".local", "bin")}, nil
}
