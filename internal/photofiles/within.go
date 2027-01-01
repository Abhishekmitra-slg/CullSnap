package photofiles

import (
	"cullsnap/internal/model"
	"path/filepath"
	"strings"
)

// IsWithin reports whether path is below dir, going by the names alone: links
// are not followed, and dir itself counts as below dir.
func IsWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// CommonDir returns the folder that holds all of these photos, or "" if there is
// none. A folder is read with its subfolders, so the first photo's is not enough.
func CommonDir(photos []model.Photo) string {
	if len(photos) == 0 {
		return ""
	}
	dir := filepath.Dir(photos[0].Path)
	for i := range photos {
		for !IsWithin(photos[i].Path, dir) {
			parent := filepath.Dir(dir)
			if parent == dir {
				return ""
			}
			dir = parent
		}
	}
	return dir
}
