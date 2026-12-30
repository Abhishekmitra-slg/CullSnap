//go:build !windows && !darwin

package paths

import (
	"os"
	"path/filepath"
)

// picturesDir follows the XDG user directories. A value equal to the home folder
// means that the user turned the Pictures folder off.
func picturesDir(home string) string {
	fallback := filepath.Join(home, "Pictures")

	dir := os.Getenv("XDG_PICTURES_DIR")
	if !filepath.IsAbs(dir) {
		configHome := os.Getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(configHome) {
			configHome = filepath.Join(home, ".config")
		}
		// The user's own environment names the folder, and the file is only parsed.
		data, err := os.ReadFile(filepath.Join(configHome, "user-dirs.dirs")) //nolint:gosec // see above
		if err != nil {
			return fallback
		}
		var ok bool
		if dir, ok = parseUserDirs(string(data), "XDG_PICTURES_DIR", home); !ok {
			return fallback
		}
	}

	if filepath.Clean(dir) == filepath.Clean(home) {
		return fallback
	}
	return filepath.Clean(dir)
}
