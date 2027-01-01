package export

import (
	"cullsnap/internal/raw"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxNumber = 100000

// occupied is what already has a name in the destination. Names are compared without
// case, because many drives ignore it.
type occupied struct {
	names map[string]bool
	shots map[raw.ShotKey]bool
	edits map[raw.ShotKey]bool
	dir   string
}

func readOccupied(dir string) (*occupied, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read destination directory: %w", err)
	}
	t := &occupied{
		names: make(map[string]bool, len(entries)),
		shots: make(map[raw.ShotKey]bool, len(entries)),
		edits: make(map[raw.ShotKey]bool),
		dir:   dir,
	}
	for _, entry := range entries {
		t.add(entry.Name())
	}
	return t, nil
}

func (t *occupied) add(name string) {
	key := raw.ShotKeyOf(filepath.Join(t.dir, name))
	t.names[strings.ToLower(name)] = true
	t.shots[key] = true
	if raw.IsSidecar(name) {
		t.edits[key] = true
	}
}

// free returns the destination paths for one shot's files, all with the same
// number or none. A free name is not enough: editors apply "IMG_1.xmp" to any
// photo called IMG_1, so a shot is also numbered if it would share its name with
// a shot that is there and either has an .xmp file.
func (t *occupied) free(files []string, prefix string) ([]string, error) {
	withEdits := false
	for _, path := range files {
		withEdits = withEdits || raw.IsSidecar(path)
	}
next:
	for number := range maxNumber {
		paths := make([]string, 0, len(files))
		for _, path := range files {
			name := filepath.Base(path)
			// A file exported this way before has its date already.
			if !strings.HasPrefix(name, prefix) {
				name = prefix + name
			}
			if number > 0 {
				stem, ext := raw.SplitShotPath(name)
				name = fmt.Sprintf("%s_%d%s", stem, number, ext)
			}
			target := filepath.Join(t.dir, name)
			key := raw.ShotKeyOf(target)
			if t.names[strings.ToLower(name)] || t.edits[key] || (withEdits && t.shots[key]) {
				continue next
			}
			paths = append(paths, target)
		}
		return paths, nil
	}
	return nil, fmt.Errorf("failed to find a free name for %s", filepath.Base(files[0]))
}
