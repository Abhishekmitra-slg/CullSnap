package paths

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// picturesDir asks Windows, because the user or OneDrive can move the folder.
func picturesDir(home string) string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return filepath.Join(home, "Pictures")
	}
	return dir
}
