package exporting

import (
	"cullsnap/internal/logger"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shirou/gopsutil/v3/disk"
)

const exportDestinationKey = "export_destination"

// Place is what the export sheet says about where the files go.
type Place struct {
	// Destination is the given folder, or else the one of the last export, or empty.
	Destination string `json:"destination"`
	// FolderExists reports that the new folder is there already. Files are added to
	// it and nothing in it is replaced.
	FolderExists bool `json:"folderExists"`
	// Missing reports that the destination can't be found, so nothing can go there.
	Missing bool `json:"missing"`
	// FreeBytes is the free space of the drive, or -1 if it can't be read.
	FreeBytes int64 `json:"freeBytes"`
}

// Place describes where an export would go. An empty destDir stands for the
// destination of the last export.
func (s *Service) Place(destDir, folderName string) (place Place, err error) {
	if destDir == "" {
		destDir, err = s.store.GetConfig(exportDestinationKey)
		if err != nil {
			return Place{}, fmt.Errorf("failed to read the last export destination: %w", err)
		}
	}
	place = Place{Destination: destDir, FreeBytes: -1}
	if destDir == "" {
		return place, nil
	}
	if !isDir(destDir) {
		place.Missing = true
		return place, nil
	}
	if folderName != "" {
		_, statErr := os.Stat(filepath.Join(destDir, folderName))
		place.FolderExists = statErr == nil
	}
	if usage, usageErr := disk.Usage(destDir); usageErr == nil {
		place.FreeBytes = int64(min(usage.Free, uint64(1)<<62))
	} else {
		logger.Log.Debug("export: cannot read the free space", "dir", destDir, "error", usageErr)
	}
	return place, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// rememberDestination offers this destination again at the next export. The
// export itself must not fail for it.
func (s *Service) rememberDestination(destDir string) {
	if err := s.store.SetConfig(exportDestinationKey, destDir); err != nil {
		logger.Log.Warn("export: failed to remember the destination", "error", err)
	}
}
