package connect

import (
	"cullsnap/internal/connection"
	"cullsnap/internal/logger"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
)

// mayWorkOn reports whether dir is a folder the connection may see, and returns
// it as CullSnap knows it, which is how marks are filed: a program may write the
// same folder in another way. Anything that cannot be read or understood counts
// as no.
func mayWorkOn(c *connection.Connection, dir, shown string, recent func() ([]string, error)) (known string, ok bool) {
	opened, err := recent()
	if err != nil {
		logger.Log.Warn("connect: the recent folders cannot be read", slog.Any("error", err))
	}
	var roots []string
	switch c.Folders {
	case connection.FolderShown:
		if shown != "" {
			roots = []string{shown}
		}
	case connection.FoldersOpened:
		roots = opened
	default:
		if err := json.Unmarshal([]byte(c.Folders), &roots); err != nil {
			logger.Log.Warn("connect: the folders of a connection cannot be read", slog.String("connection", c.ID), slog.Any("error", err))
			return "", false
		}
	}
	// Links are followed on both sides, so that one inside a permitted folder
	// does not lead out of it.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	permitted := slices.ContainsFunc(roots, func(root string) bool {
		root, err := filepath.EvalSymlinks(root)
		return err == nil && below(root, resolved)
	})
	if !permitted {
		return "", false
	}
	for _, name := range append([]string{shown}, opened...) {
		if same, err := filepath.EvalSymlinks(name); name != "" && err == nil && same == resolved {
			return name, true
		}
	}
	return dir, true
}

// below reports whether path is root or lies inside it.
func below(root, path string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	prefix := strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator)
	return path == root || strings.HasPrefix(path, prefix)
}
