package photofiles

import (
	"path/filepath"
	"strings"
)

// IsWithin reports whether path is below dir, going by the names alone: links
// are not followed, and dir itself counts as below dir.
func IsWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
