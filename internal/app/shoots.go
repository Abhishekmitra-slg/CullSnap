package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"fmt"
	"time"
)

const (
	// maxRecentShoots is how many cards the welcome view has room for.
	maxRecentShoots = 8
	keysHintKey     = "keys_hint_closed"
)

// RecentShoot is a folder that was opened before, as the welcome view shows it.
type RecentShoot struct {
	Path string `json:"path"`
	// Photos is how many photos and videos it held when it was last read, or -1
	// if that was not recorded.
	Photos int `json:"photos"`
	// Date is that of its oldest file, as RFC 3339, or empty.
	Date string `json:"date"`
	// Cover is the path of a cached thumbnail, or empty.
	Cover string `json:"cover"`
}

// GetRecentShoots describes the folders opened last. It answers from the database
// and the thumbnail cache alone and never looks at a folder, because a recent
// folder can be on a sleeping or missing drive.
func (a *App) GetRecentShoots() (shoots []RecentShoot, err error) {
	_, end, err := a.begin("recent folders")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	dirs, err := a.store.GetRecents()
	if err != nil {
		return nil, fmt.Errorf("failed to list the recent folders: %w", err)
	}
	summaries, err := a.store.GetShootSummaries()
	if err != nil {
		return nil, fmt.Errorf("failed to describe the recent folders: %w", err)
	}
	if len(dirs) > maxRecentShoots {
		dirs = dirs[:maxRecentShoots]
	}

	shoots = make([]RecentShoot, 0, len(dirs))
	for _, dir := range dirs {
		shoot := RecentShoot{Path: dir, Photos: -1}
		if summary, ok := summaries[dir]; ok {
			shoot.Photos = summary.Photos
			if summary.FirstTaken != 0 {
				shoot.Date = time.Unix(0, summary.FirstTaken).Format(time.RFC3339)
			}
			if summary.CoverPath != "" && a.thumbCache != nil {
				shoot.Cover = a.thumbCache.GetCachedPath(summary.CoverPath, time.Unix(0, summary.CoverModified))
			}
		}
		shoots = append(shoots, shoot)
	}
	return shoots, nil
}

// shootSummary collects what the welcome view shows of a folder while it is read.
type shootSummary struct {
	storage.ShootSummary
	coverIsVideo bool
}

// add counts a batch of the folder's files. A photo stands for the folder before a
// video does, because the picture of a video needs FFmpeg.
func (s *shootSummary) add(batch []model.Photo) {
	for i := range batch {
		file := &batch[i]
		s.Photos++
		var taken int64
		if !file.TakenAt.IsZero() {
			taken = file.TakenAt.UnixNano()
		}
		if taken != 0 && (s.FirstTaken == 0 || taken < s.FirstTaken) {
			s.FirstTaken = taken
		}
		if s.CoverPath == "" || (s.coverIsVideo && !file.IsVideo) {
			s.CoverPath, s.CoverModified, s.coverIsVideo = file.Path, file.TakenAt.UnixNano(), file.IsVideo
		}
	}
}

// saveShootSummary records a folder that was read to the end. The welcome view is
// the only loser if it fails, so the scan goes on.
func (a *App) saveShootSummary(dir string, summary shootSummary) {
	if a.store == nil { // tests of the scan alone have none
		return
	}
	if err := a.store.SaveShootSummary(dir, summary.ShootSummary); err != nil {
		logger.Log.Warn("app: could not record what a folder holds", "path", dir, "error", err)
	}
}

// ShouldShowKeysHint reports whether the line with the main keys has yet to be closed.
func (a *App) ShouldShowKeysHint() (bool, error) {
	closed, err := a.store.GetConfig(keysHintKey)
	if err != nil {
		return false, fmt.Errorf("failed to read whether the keys were shown: %w", err)
	}
	return closed != "true", nil
}

// CloseKeysHint keeps the line with the main keys from coming back.
func (a *App) CloseKeysHint() error {
	if err := a.store.SetConfig(keysHintKey, "true"); err != nil {
		return fmt.Errorf("failed to remember that the keys were shown: %w", err)
	}
	return nil
}
