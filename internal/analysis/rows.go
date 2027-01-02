package analysis

import (
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"fmt"
	"os"
)

// LocalScoring reports whether the models of this computer can score photos.
func (r *Runner) LocalScoring() bool {
	return r.registry != nil && r.registry.Available()
}

// EnsureScoreRow gives a photo the row that its description hangs on, where the
// models of this computer can't make one. It never replaces a result.
func (r *Runner) EnsureScoreRow(by trace.By, photoPath string) error {
	info, err := os.Stat(photoPath)
	if err != nil {
		return fmt.Errorf("failed to look up photo: %w", err)
	}
	earlier, err := r.dropOutdatedDescription(by, photoPath, info)
	if err != nil {
		return err
	}
	if earlier != nil && !FileChanged(earlier, info) {
		return nil
	}
	if StaleMeasurement(earlier, info) {
		return fmt.Errorf("the photo was changed since it was analyzed: %s", photoPath)
	}
	provider := ""
	if raw.IsTurned(photoPath) {
		provider = UnmeasuredTurned
	}
	if err := r.store.SaveAIScore(by, &storage.AIScore{
		PhotoPath: photoPath, Provider: provider, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
	}); err != nil {
		return fmt.Errorf("failed to store the row of a photo: %w", err)
	}
	return nil
}
