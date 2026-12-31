package export

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/photoinfo"
	"cullsnap/internal/raw"
	"os"
	"slices"
	"time"
)

// datePrefix returns "2026-05-01_" for a shot taken on that day. All files of the
// shot get the same one, so that edit files and Live Photo videos keep the name of
// their photo.
//
// The camera's date is used. Without one, as with most videos, the date of the file
// stands in, which is also what the app sorts such a photo by.
func (u *unit) datePrefix() string {
	// The picked photos first, then the files that came along.
	var photos []string
	for i := range u.picked {
		photos = append(photos, u.picked[i].Path)
	}
	for _, path := range slices.Concat(photos, u.files) {
		if raw.IsSidecar(path) || isVideo(path) {
			continue
		}
		taken, err := photoinfo.TakenAt(path)
		if err != nil {
			logger.Log.Debug("export: no capture date", "path", path, "error", err)
			continue
		}
		if len(taken) < len(time.DateOnly) {
			continue
		}
		// Cameras without a clock write zeros.
		if day, err := time.Parse(time.DateOnly, taken[:len(time.DateOnly)]); err == nil && day.Year() > 1 {
			return day.Format(time.DateOnly) + "_"
		}
	}
	info, err := os.Stat(u.picked[0].Path)
	if err != nil {
		// The export of the file fails too, and says why.
		logger.Log.Debug("export: no date for the name", "path", u.picked[0].Path, "error", err)
		return ""
	}
	return info.ModTime().Format(time.DateOnly) + "_"
}
