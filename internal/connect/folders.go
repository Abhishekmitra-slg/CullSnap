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

// mayWorkOn reports whether the folder the window shows is one the connection
// may see. Anything that cannot be read or understood counts as no.
func mayWorkOn(c *connection.Connection, dir string, recent func() ([]string, error)) bool {
	var roots []string
	switch c.Folders {
	case connection.FolderShown:
		return true
	case connection.FoldersOpened:
		opened, err := recent()
		if err != nil {
			logger.Log.Warn("connect: the recent folders cannot be read", slog.Any("error", err))
			return false
		}
		roots = opened
	default:
		if err := json.Unmarshal([]byte(c.Folders), &roots); err != nil {
			logger.Log.Warn("connect: the folders of a connection cannot be read", slog.String("connection", c.ID), slog.Any("error", err))
			return false
		}
	}
	// Links are followed on both sides, so that one inside a permitted folder
	// does not lead out of it.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(roots, func(root string) bool {
		root, err := filepath.EvalSymlinks(root)
		return err == nil && below(root, resolved)
	})
}

// below reports whether path is root or lies inside it.
func below(root, path string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	prefix := strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator)
	return path == root || strings.HasPrefix(path, prefix)
}
