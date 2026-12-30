package updater

import (
	"cullsnap/internal/logger"
	"os"
	"path/filepath"
	"strings"
)

// upgradeCommand updates a Homebrew install. "brew update" comes first because
// Homebrew does not fetch the tap on every upgrade, so it may not know the new
// version yet. UpdateToast.tsx shows the same command.
const upgradeCommand = "brew update && brew upgrade --cask cullsnap"

// homebrewPrefixes lists where Homebrew may be installed: the Apple silicon and
// Intel defaults, and a custom one if the environment names it. An app started
// from the Finder has no HOMEBREW_PREFIX, so the defaults must stand alone.
func homebrewPrefixes() []string {
	prefixes := []string{"/opt/homebrew", "/usr/local"}
	if custom := os.Getenv("HOMEBREW_PREFIX"); custom != "" {
		prefixes = append(prefixes, custom)
	}
	return prefixes
}

// isCaskInstall reports whether Homebrew installed the program at exe.
//
// The path alone does not show it: "brew install --cask" moves CullSnap.app to
// /Applications and leaves a link to it in its Caskroom. So the app counts as
// Homebrew's only if such an entry leads to the very bundle that is running. A
// copy downloaded by hand has none, even on a Mac that also has the cask.
func isCaskInstall(exe string, prefixes []string) bool {
	bundle := appBundle(exe)
	if bundle == "" {
		return false
	}
	running, err := os.Stat(bundle) //nolint:gosec // G703: the folder of the running program
	if err != nil {
		logger.Log.Debug("Homebrew check: cannot read the app bundle", "bundle", bundle, "error", err)
		return false
	}
	for _, prefix := range prefixes {
		// Glob fails only on a malformed pattern, which a custom prefix could cause.
		entries, err := filepath.Glob(filepath.Join(prefix, "Caskroom", "cullsnap", "*", "*.app"))
		if err != nil {
			logger.Log.Debug("Homebrew check: cannot list the Caskroom", "prefix", prefix, "error", err)
			continue
		}
		for _, entry := range entries {
			// Stat follows the link. An old link that leads nowhere is skipped.
			installed, err := os.Stat(entry)
			if err == nil && os.SameFile(running, installed) {
				logger.Log.Debug("Homebrew check: installed as a cask", "bundle", bundle, "entry", entry)
				return true
			}
		}
	}
	logger.Log.Debug("Homebrew check: not a cask install", "bundle", bundle)
	return false
}

// appBundle returns the .app folder that holds exe, or "" if there is none.
func appBundle(exe string) string {
	for dir := filepath.Dir(exe); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if strings.HasSuffix(dir, ".app") {
			return dir
		}
	}
	return ""
}
