// Package paths is the only code that knows where CullSnap keeps its data.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// DataDirEnv names an environment variable that moves every root folder below the
// absolute path it holds. It exists so that tests and builds never touch real data.
// Sign-in tokens in the system keychain and files in the system's temp folder are
// not redirected.
const DataDirEnv = "CULLSNAP_DATA_DIR"

const appName = "CullSnap"

// ImportsDirName is the folder that CullSnap creates for imported photos.
const ImportsDirName = appName + " Imports"

// Layout holds the root folders. Methods return the full path of each item.
type Layout struct{ Config, Cache, Runtime, Pictures string }

// Resolve returns the folders for this user. It creates nothing on disk and does
// not log, because it runs before the logger is initialised.
func Resolve() (Layout, error) {
	if dir := os.Getenv(DataDirEnv); dir != "" {
		if !filepath.IsAbs(dir) {
			return Layout{}, fmt.Errorf("%s must be an absolute path, got %q", DataDirEnv, dir)
		}
		return Layout{
			Config:   filepath.Join(dir, "config"),
			Cache:    filepath.Join(dir, "cache"),
			Runtime:  filepath.Join(dir, "runtime"),
			Pictures: filepath.Join(dir, "Pictures"),
		}, nil
	}

	config, err := os.UserConfigDir()
	if err != nil {
		return Layout{}, fmt.Errorf("find config folder: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Layout{}, fmt.Errorf("find home folder: %w", err)
	}
	l := Layout{
		Config:   filepath.Join(config, appName),
		Runtime:  filepath.Join(home, ".cullsnap"),
		Pictures: picturesDir(home),
	}
	if cache, err := os.UserCacheDir(); err == nil {
		l.Cache = filepath.Join(cache, appName)
	} else {
		// Thumbnails can be rebuilt, so a system without a cache folder must not
		// stop the app from starting. Keep them with the other downloaded files.
		l.Cache = filepath.Join(l.Runtime, "cache")
	}
	return l, nil
}

// Database is the SQLite database file.
func (l Layout) Database() string { return filepath.Join(l.Config, "cullsnap.db") }

// Log is the log file.
func (l Layout) Log() string { return filepath.Join(l.Config, "cullsnap.log") }

// Tokens is the folder for sign-in tokens that the system keychain cannot hold. It
// is not in the cache, where the system or a cleanup tool would sign the user out.
func (l Layout) Tokens() string { return filepath.Join(l.Config, "tokens") }

// Previews is the cache of JPEG previews of RAW photos.
func (l Layout) Previews() string { return filepath.Join(l.Cache, "previews") }

// EarlierPreviews is where earlier versions cached RAW previews.
func (l Layout) EarlierPreviews() string { return filepath.Join(l.Runtime, "previews") }

// Home returns the user's home folder.
func Home() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return home, nil
}

// Thumbs is the thumbnail cache, the default of the cacheDir setting.
func (l Layout) Thumbs() string { return filepath.Join(l.Cache, "thumbs") }

// ImportStaging is the folder for files that are still being imported.
func (l Layout) ImportStaging() string { return filepath.Join(l.Cache, "import-staging") }

// DefaultImports is the folder that imported photos go to by default.
func (l Layout) DefaultImports() string { return filepath.Join(l.Pictures, ImportsDirName) }
