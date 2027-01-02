package analysis

import (
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"os"
)

// Clear makes the next analysis process every photo of a folder again.
// Names, merges and hidden people carry over to it, unless forgetPeople is set,
// which is the only way to undo a merge.
func (r *Runner) Clear(folderPath string, forgetPeople bool) error {
	logger.Log.Info("analysis: clearing AI data", "folder", folderPath, "forgetPeople", forgetPeople)
	// Before anything is deleted: a drive that is not connected has not lost its
	// photos, and they could not be analysed again. Its folder can still be there, empty.
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		logger.Log.Error("analysis: AI data not cleared, folder cannot be read", "folder", folderPath, "error", err)
		return fmt.Errorf("open folder: %w", err)
	}
	if len(entries) == 0 {
		logger.Log.Error("analysis: AI data not cleared, folder is empty", "folder", folderPath)
		return errors.New("the folder is empty. If it is on a drive, check that the drive is connected")
	}
	// The scores stay until they are replaced, because a photo that cannot be
	// analysed this time, or is not reached before a cancel, would lose its people.
	by, err := r.store.Person()
	if err != nil {
		return err
	}
	if err := r.store.OutdateAIData(by, folderPath, forgetPeople, LocalDescriptions()); err != nil {
		logger.Log.Error("analysis: failed to mark AI data as outdated", "error", err)
		return fmt.Errorf("clear AI data: %w", err)
	}
	if err := r.ForgetMissing(by, folderPath); err != nil {
		return err
	}
	return r.ClearFacePictures()
}

// ClearFacePictures removes the cached pictures of faces, which would otherwise stay
// after what they were made from is gone.
func (r *Runner) ClearFacePictures() error {
	if r.thumbs() == nil {
		return nil
	}
	if err := cullImage.ClearFacePictures(r.thumbs().CacheDir()); err != nil {
		logger.Log.Error("analysis: pictures of faces not removed", "error", err)
		return fmt.Errorf("clear AI data: %w", err)
	}
	return nil
}

// ForgetMissing removes the AI data of photos that are no longer in a folder,
// which no analysis would replace.
func (r *Runner) ForgetMissing(by trace.By, folderPath string) error {
	scores, err := r.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return fmt.Errorf("load scores: %w", err)
	}
	for i := range scores {
		if _, err := os.Stat(scores[i].PhotoPath); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		logger.Log.Debug("analysis: forgetting missing photo", "path", scores[i].PhotoPath)
		if err := r.store.DeleteAIDataForPhoto(by, scores[i].PhotoPath, trace.WhyPhotoGone); err != nil {
			return fmt.Errorf("forget missing photo: %w", err)
		}
	}
	return nil
}
