// Package shots tells which files of a folder belong to one shot: a photo, the RAW
// or JPEG that the camera wrote next to it, its edit files and a Live Photo's
// video. Everything that moves or copies a photo asks here, so that all of them
// agree on what has to stay together.
package shots

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Shot is one photo and the files that belong to it.
type Shot struct {
	Photo      string   // the file that stands for the shot
	Companions []string // other photo files of the shot, such as the RAW next to a JPEG
	Sidecars   []string // edit files, such as .xmp
	LiveVideos []string // the video of a Live Photo
}

// PhotoFiles returns the viewable files of the shot: Photo first, then its companions.
func (s *Shot) PhotoFiles() []string {
	return append([]string{s.Photo}, s.Companions...)
}

// Files returns every file that has to move with the shot.
func (s *Shot) Files() []string {
	return slices.Concat(s.PhotoFiles(), s.LiveVideos, s.Sidecars)
}

// Group turns the files of one or more folders into shots, in the order of photos.
// sidecars are the edit files found beside them and others are all remaining
// files: a Live Photo's video is one of those, and a file of an unknown type can
// share a name with an edit file, which then has no clear owner.
//
// The only error is that ctx ended while files were read.
func Group(ctx context.Context, photos, sidecars, others []string) ([]*Shot, error) {
	found := groupShots(photos)
	// Videos come first: once a video belongs to a photo, "IMG_1.xmp" can too.
	sidecars, others, err := attachLiveVideos(ctx, found, sidecars, others)
	if err != nil {
		return nil, fmt.Errorf("failed to pair Live Photo videos: %w", err)
	}
	attachSidecars(found, sidecars, others)
	return found, nil
}

// groupShots turns file paths into photos. A RAW file and the JPEG or HEIC with the
// same name in the same folder are one photo, because the camera wrote them for one
// shot. Comparing them with each other would always report a duplicate and split
// them up.
//
// The JPEG or else the HEIC represents the shot, since a RAW preview may not decode.
// Files without a RAW stay separate photos: a JPEG next to a HEIC is a converted
// copy, which is a duplicate.
func groupShots(paths []string) []*Shot {
	type shot struct{ jpegs, heics, raws []string }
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
		case raw.IsHEICExt(ext):
			s.heics = append(s.heics, path)
		case raw.IsRAWExt(ext):
			s.raws = append(s.raws, path)
		}
	}

	photos := make([]*Shot, 0, len(paths))
	shotsWithRAW := 0
	for _, path := range paths {
		s := shots[raw.ShotKeyOf(path)]
		files := slices.Concat(s.jpegs, s.heics, s.raws)
		belongsToRAW := len(s.raws) > 0 && len(files) > len(s.raws) && slices.Contains(files, path)
		switch {
		case !belongsToRAW:
			photos = append(photos, &Shot{Photo: path})
		case path == files[0]:
			photos = append(photos, &Shot{Photo: path, Companions: files[1:]})
			shotsWithRAW++
		}
	}
	if logger.Log != nil {
		logger.Log.Debug("shots: grouped files into photos", "files", len(paths), "photos", len(photos), "joinedWithRAW", shotsWithRAW)
	}
	return photos
}

// attachSidecars assigns edit files to the photos they belong to, so that moving a
// photo does not separate it from its edits.
//
//   - IMG_1.CR3.xmp belongs to the file IMG_1.CR3.
//   - IMG_1.xmp belongs to the RAW file IMG_1, since editors write edits into other
//     formats directly. Without a RAW it belongs to the photo if no other file has
//     that name, not even one of a type that the app does not know.
//
// An edit file that could belong to several files stays where it is, because
// moving it could take the edits away from a photo that is kept.
func attachSidecars(photos []*Shot, sidecars, otherFiles []string) {
	byPath := make(map[string]*Shot)
	byLowerPath := make(map[string][]*Shot)
	type owners struct {
		withRAW []*Shot
		all     int // photos and other files with this name
		any     *Shot
	}
	byShot := make(map[raw.ShotKey]*owners)
	ownersOf := func(path string) *owners {
		key := raw.ShotKeyOf(path)
		if byShot[key] == nil {
			byShot[key] = &owners{}
		}
		return byShot[key]
	}
	for _, p := range photos {
		o := ownersOf(p.Photo)
		o.all++
		o.any = p
		hasRAW := false
		for _, file := range p.PhotoFiles() {
			byPath[file] = p
			byLowerPath[strings.ToLower(file)] = append(byLowerPath[strings.ToLower(file)], p)
			hasRAW = hasRAW || raw.IsRAWExt(filepath.Ext(file))
		}
		if hasRAW {
			o.withRAW = append(o.withRAW, p)
		}
	}
	for _, path := range otherFiles {
		ownersOf(path).all++
	}

	for _, sidecar := range sidecars {
		var owner *Shot
		if _, ext := raw.SplitShotPath(sidecar); !strings.EqualFold(ext, raw.SidecarExt) {
			// Tools mix cases, but on some disks A.jpg and a.jpg are different photos.
			file := strings.TrimSuffix(sidecar, filepath.Ext(sidecar))
			owner = byPath[file]
			if candidates := byLowerPath[strings.ToLower(file)]; owner == nil && len(candidates) == 1 {
				owner = candidates[0]
			}
		} else {
			switch o := ownersOf(sidecar); {
			case len(o.withRAW) == 1:
				owner = o.withRAW[0]
			case len(o.withRAW) == 0 && o.all == 1:
				owner = o.any // nil if the only file is not a photo
			}
		}
		if owner == nil {
			if logger.Log != nil {
				logger.Log.Debug("shots: edit file has no clear owner, leaving it", "path", sidecar)
			}
			continue
		}
		owner.Sidecars = append(owner.Sidecars, sidecar)
	}
}
