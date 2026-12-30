package raw

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// earlierPreviewName matches what CachePreview writes, and nothing a user would name.
var earlierPreviewName = regexp.MustCompile(`^[0-9a-f]{32}\.jpg(\.tmp)?$`)

// RemoveEarlierPreviews deletes the previews that earlier versions cached in dir,
// then dir if that leaves it empty. They are made again when needed. Any other file
// stays, and so does everything if dir is also the current cache.
func RemoveEarlierPreviews(ctx context.Context, dir, current string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check the old preview cache: %w", err)
	}
	if now, err := os.Stat(current); err == nil && os.SameFile(info, now) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("list the old preview cache: %w", err)
	}

	removed, kept := 0, 0
	var failed error
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !e.Type().IsRegular() || !earlierPreviewName.MatchString(e.Name()) {
			kept++
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			kept++
			failed = errors.Join(failed, err)
			continue
		}
		removed++
	}
	logger.Log.Info("raw: removed old previews", "dir", dir, "removed", removed, "kept", kept)
	if failed != nil {
		return fmt.Errorf("remove old previews: %w", failed)
	}
	if kept == 0 {
		if err := os.Remove(dir); err != nil {
			return fmt.Errorf("remove the old preview cache: %w", err)
		}
	}
	return nil
}
