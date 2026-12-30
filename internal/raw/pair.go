package raw

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"path/filepath"
	"strings"
)

var jpegExtensions = map[string]bool{
	".jpg": true, ".jpeg": true,
}

// ShotKey identifies the files that a camera wrote for one shot.
type ShotKey struct {
	dir  string
	base string // lowercase, no extension
}

// ShotKeyOf returns the key of a file: its folder and its name without the
// extension, ignoring case because cameras and tools mix cases.
func ShotKeyOf(path string) ShotKey {
	name := filepath.Base(path)
	return ShotKey{
		dir:  filepath.Dir(path),
		base: strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name))),
	}
}

// IsJPEGExt returns true if the given extension (with leading dot) is a JPEG extension.
func IsJPEGExt(ext string) bool {
	return jpegExtensions[strings.ToLower(ext)]
}

// PairRAWJPEG identifies RAW+JPEG companion pairs in a photo list.
// Same base filename + same directory = pair. Case-insensitive.
// RAW is primary, JPEG is marked as companion.
func PairRAWJPEG(photos []model.Photo) []model.Photo {
	rawFiles := make(map[ShotKey]int)
	jpegFiles := make(map[ShotKey]int)

	for i := range photos {
		ext := strings.ToLower(filepath.Ext(photos[i].Path))
		key := ShotKeyOf(photos[i].Path)

		if IsRAWExt(ext) {
			rawFiles[key] = i
		} else if IsJPEGExt(ext) {
			jpegFiles[key] = i
		}
	}

	pairCount := 0
	for key, rawIdx := range rawFiles {
		jpegIdx, hasCompanion := jpegFiles[key]
		if !hasCompanion {
			continue
		}

		photos[rawIdx].CompanionPath = photos[jpegIdx].Path
		photos[jpegIdx].CompanionPath = photos[rawIdx].Path
		photos[jpegIdx].IsRAWCompanion = true

		pairCount++
		logger.Log.Debug("raw: paired RAW+JPEG", "raw", photos[rawIdx].Path, "jpeg", photos[jpegIdx].Path)
	}

	unpaired := len(rawFiles) - pairCount
	logger.Log.Info("raw: pairing complete",
		"totalFiles", len(photos),
		"pairs", pairCount,
		"unpairedRAW", unpaired,
		"unpairedJPEG", len(jpegFiles)-pairCount,
	)

	return photos
}
