package dedupe

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"path/filepath"
)

// Files returns every file of the photo: Path first, then its companions.
func (p *PhotoInfo) Files() []string {
	return append([]string{p.Path}, p.Companions...)
}

// groupShots turns file paths into photos. A RAW file and the JPEG with the same
// name in the same folder are one photo, because the camera wrote both for one
// shot. Comparing them with each other would always report a duplicate and split
// the pair.
//
// The JPEG represents the pair: it always decodes, while a RAW preview may not.
// Files without such a partner stay separate photos.
func groupShots(paths []string) []*PhotoInfo {
	type shot struct{ jpegs, raws []string }
	shots := make(map[raw.ShotKey]*shot)
	for _, path := range paths {
		key := raw.ShotKeyOf(path)
		s := shots[key]
		if s == nil {
			s = &shot{}
			shots[key] = s
		}
		switch ext := filepath.Ext(path); {
		case raw.IsJPEGExt(ext):
			s.jpegs = append(s.jpegs, path)
		case raw.IsRAWExt(ext):
			s.raws = append(s.raws, path)
		}
	}

	photos := make([]*PhotoInfo, 0, len(paths))
	pairs := 0
	for _, path := range paths {
		s := shots[raw.ShotKeyOf(path)]
		ext := filepath.Ext(path)
		isPair := len(s.jpegs) > 0 && len(s.raws) > 0 && (raw.IsJPEGExt(ext) || raw.IsRAWExt(ext))
		switch {
		case !isPair:
			photos = append(photos, &PhotoInfo{Path: path})
		case path == s.jpegs[0]:
			companions := append([]string(nil), s.jpegs[1:]...)
			photos = append(photos, &PhotoInfo{Path: path, Companions: append(companions, s.raws...)})
			pairs++
		}
	}
	if logger.Log != nil {
		logger.Log.Debug("dedupe: grouped files into photos", "files", len(paths), "photos", len(photos), "rawJpegPairs", pairs)
	}
	return photos
}
