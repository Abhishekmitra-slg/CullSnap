package dedupe

import (
	"context"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PhotosInFolder groups the files of one folder into photos, by the same rules as
// a search does. Hidden entries of root and below are left out.
func PhotosInFolder(ctx context.Context, root, dir string) ([]*PhotoInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", dir, err)
	}
	var paths, sidecars, otherFiles []string
	extensions := raw.ImageExtensions()
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		switch {
		case entry.IsDir() || scanner.IsHidden(root, path):
		case extensions[strings.ToLower(filepath.Ext(path))]:
			paths = append(paths, path)
		case raw.IsSidecar(path):
			sidecars = append(sidecars, path)
		default:
			otherFiles = append(otherFiles, path)
		}
	}
	return groupPhotos(ctx, paths, sidecars, otherFiles)
}
