package app

import (
	"cullsnap/internal/analysis"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"fmt"
	"os"
)

// localScoring reports whether the models of this computer can score photos.
func (a *App) localScoring() bool {
	return a.registry != nil && a.registry.Available()
}

// ensureScoreRow gives a photo the row that its description hangs on, where the
// models of this computer can't make one. It never replaces a result.
func (a *App) ensureScoreRow(by trace.By, photoPath string) error {
	info, err := os.Stat(photoPath)
	if err != nil {
		return fmt.Errorf("failed to look up photo: %w", err)
	}
	earlier, err := a.dropOutdatedDescription(by, photoPath, info)
	if err != nil {
		return err
	}
	if earlier != nil && !analysis.FileChanged(earlier, info) {
		return nil
	}
	if analysis.StaleMeasurement(earlier, info) {
		return fmt.Errorf("the photo was changed since it was analyzed: %s", photoPath)
	}
	provider := ""
	if raw.IsTurned(photoPath) {
		provider = analysis.UnmeasuredTurned
	}
	if err := a.store.SaveAIScore(by, &storage.AIScore{
		PhotoPath: photoPath, Provider: provider, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
	}); err != nil {
		return fmt.Errorf("failed to store the row of a photo: %w", err)
	}
	return nil
}
