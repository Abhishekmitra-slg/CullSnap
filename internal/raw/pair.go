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
	stem, _ := SplitShotPath(path)
	return ShotKey{
		dir:  filepath.Dir(stem),
		base: strings.ToLower(filepath.Base(stem)),
	}
}

// SidecarExt is the extension of the files in which photo editors store edits,
// ratings and keywords for a photo they do not modify.
const SidecarExt = ".xmp"

// LiveVideoExt is the extension of the video of a Live Photo.
const LiveVideoExt = ".mov"

// videoExtensions are the videos that the app lists.
var videoExtensions = map[string]bool{
	".mp4": true, ".mov": true, ".webm": true, ".mkv": true, ".avi": true,
}

// IsVideoExt reports whether an extension (with leading dot) is that of a video.
func IsVideoExt(ext string) bool {
	return videoExtensions[strings.ToLower(ext)]
}

// IsSidecar reports whether path is an edit file that belongs to a photo.
func IsSidecar(path string) bool {
	return strings.EqualFold(filepath.Ext(path), SidecarExt)
}

// SplitShotPath splits a path into the part that all files of a shot share and the
// rest. Adobe names the edits of IMG_1.CR3 "IMG_1.xmp", while darktable and digiKam
// use "IMG_1.CR3.xmp". The shared part is IMG_1 for all of these, and also for the
// "IMG_1.MOV.xmp" of a video, which has to keep the name of its video.
func SplitShotPath(path string) (stem, ext string) {
	ext = filepath.Ext(path)
	stem = strings.TrimSuffix(path, ext)
	if IsSidecar(path) {
		inner := filepath.Ext(stem)
		if ImageExtensions()[strings.ToLower(inner)] || IsVideoExt(inner) {
			stem = strings.TrimSuffix(stem, inner)
			ext = inner + ext
		}
	}
	return stem, ext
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
