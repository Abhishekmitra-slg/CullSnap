package app

import "cullsnap/internal/logger"

// GetMediaURL returns the address that the pages of the app load photos and videos from.
// It contains the secret of the media server, so it must not be logged.
func (a *App) GetMediaURL() string {
	logger.Log.Debug("GetMediaURL called", "available", a.MediaURL != "")
	return a.MediaURL
}
