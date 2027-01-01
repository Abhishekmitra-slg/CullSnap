package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
)

// SetPhotoFlags marks photos as picked ("pick"), rejected ("reject") or neither
// ("none"), all of them or none. It takes a list so that marking many photos is
// one step. sessionID is the opened folder, as for ToggleSelection.
func (a *App) SetPhotoFlags(paths []string, sessionID, flag string) (err error) {
	_, end, err := a.begin("flagging photos")
	if err != nil {
		return err
	}
	defer end(&err)
	logger.Log.Debug("app: flagging photos", "photos", len(paths), "flag", flag)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.SetFlags(by, paths, sessionID, storage.Flag(flag)); err != nil {
		return fmt.Errorf("failed to flag %d photos: %w", len(paths), err)
	}
	return nil
}

// GetRejected returns the rejected photos below a folder.
func (a *App) GetRejected(dirPath string) (_ []string, err error) {
	_, end, err := a.begin("listing rejected photos")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	paths, err := a.store.GetRejectedInDirectory(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to list rejected photos of %s: %w", dirPath, err)
	}
	return paths, nil
}
