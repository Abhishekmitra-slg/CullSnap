package connect

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connection"
	"cullsnap/internal/filemove"
	"cullsnap/internal/logger"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// permitted returns the folders a connection may see, as they are spelled, and
// those the person has opened. Anything that cannot be read counts as none.
func permitted(c *connection.Connection, shown string, recent func() ([]string, error)) (roots, opened []string) {
	opened, err := recent()
	if err != nil {
		logger.Log.Warn("connect: the recent folders cannot be read", slog.Any("error", err))
	}
	switch c.Folders {
	case connection.FolderShown:
		roots = []string{shown}
	case connection.FoldersOpened:
		roots = opened
	default:
		if err := json.Unmarshal([]byte(c.Folders), &roots); err != nil {
			logger.Log.Warn("connect: the folders of a connection cannot be read", slog.String("connection", c.ID), slog.Any("error", err))
			return nil, opened
		}
	}
	return absolute(roots), opened
}

func absolute(folders []string) []string {
	return slices.DeleteFunc(slices.Clone(folders), func(folder string) bool { return !filepath.IsAbs(folder) })
}

// near returns the folders that dir lies below by name, or all of them if there
// is none, so that a call does not wait on the drives of other folders.
func near(folders []string, dir string) []string {
	some := slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
		return !belowByName(filepath.Clean(folder), dir)
	})
	if len(some) == 0 {
		return folders
	}
	return some
}

// followed returns each folder with its links followed, and those whose drive
// does not answer. They are looked at all at once, each with its own wait: one
// drive that is off must not hold up the others.
func (s *Scope) followed(ctx context.Context, folders []string) (resolved map[string]string, silent map[string]bool) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	resolved, silent = map[string]string{}, map[string]bool{}
	for _, folder := range folders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			target, ok, err := s.roots.at(ctx, folder, func() (string, bool) {
				target, err := filepath.EvalSymlinks(folder)
				return target, err == nil
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				silent[folder] = true
			case ok:
				resolved[folder] = target
			}
		}()
	}
	wg.Wait()
	return resolved, silent
}

// find reports whether dir is a folder the connection may see, and returns it as
// CullSnap knows it, which is how marks are filed: a program may write the same
// folder in another way.
//
// dir is the program's word. A look at a path can by itself connect to a server
// or bring up a question of the system, so dir is first compared by name, and
// the disk is asked about it only if it lies below a permitted folder.
func (s *Scope) find(ctx context.Context, c *connection.Connection, dir string) (known string, ok bool, err error) {
	shown := s.cfg.Shown()
	roots, opened := permitted(c, shown, s.cfg.Recent)
	resolved, silent := s.followed(ctx, near(roots, dir))
	var named, unanswered bool
	for _, root := range roots {
		target, answered := resolved[root]
		if belowByName(filepath.Clean(root), dir) || answered && belowByName(target, dir) {
			named = true
			unanswered = unanswered || silent[root]
		}
	}
	if !named {
		return "", false, nil
	}
	// The spellings that CullSnap uses, the one it shows first.
	spelled := absolute(slices.Concat([]string{shown}, opened, roots))
	spellings, _ := s.followed(ctx, near(spelled, dir))
	known, ok, err = s.paths.at(ctx, dir, func() (string, bool) {
		// Links are followed on both sides, so that one inside a permitted folder
		// does not lead out of it.
		target, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", false
		}
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			return "", false
		}
		if !slices.ContainsFunc(roots, func(root string) bool {
			from, answered := resolved[root]
			return answered && below(from, target) && !throughOwnFolder(from, target)
		}) {
			return "", false
		}
		return spell(target, spelled, spellings), true
	})
	if err == nil && !ok && unanswered {
		return "", false, actions.Errorf(actions.CodeFolderSlow, slowMessage)
	}
	return known, ok, err
}

// spell writes target with the spelling of a folder that CullSnap knows, and
// the rest as the disk lists it.
func spell(target string, spelled []string, followed map[string]string) string {
	var root, from string
	for _, name := range spelled {
		resolved, ok := followed[name]
		if !ok || !below(resolved, target) {
			continue
		}
		// The folder itself, or else the first that holds it.
		if root == "" || resolved == target && from != target {
			root, from = name, resolved
		}
	}
	if root == "" {
		return target
	}
	rest, err := filepath.Rel(from, target)
	if err != nil || rest == "." {
		return root
	}
	known, parent := root, from
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		part = listed(parent, part)
		known, parent = filepath.Join(known, part), filepath.Join(parent, part)
	}
	return known
}

// listed returns the name under which parent lists part. A file system that
// ignores the case of letters opens a folder under other names too.
func listed(parent, part string) string {
	entries, err := os.ReadDir(parent)
	if err != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == part }) {
		return part
	}
	want, err := os.Lstat(filepath.Join(parent, part))
	if err != nil {
		return part
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && os.SameFile(want, info) {
			return e.Name()
		}
	}
	return part
}

// throughOwnFolder reports whether path goes, below root, through a folder that
// CullSnap moves rejects or duplicates into, which no other list shows.
func throughOwnFolder(root, path string) bool {
	rest, err := filepath.Rel(root, path)
	return err != nil || slices.ContainsFunc(strings.Split(rest, string(filepath.Separator)), filemove.IsOwnFolder)
}

// belowByName is below for a path as a program wrote it, before the disk is
// asked: on Windows and macOS the case of letters does not tell paths apart.
func belowByName(root, path string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return below(strings.ToLower(root), strings.ToLower(path))
	}
	return below(root, path)
}

// below reports whether path is root or lies inside it.
func below(root, path string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	prefix := strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator)
	return path == root || strings.HasPrefix(path, prefix)
}
