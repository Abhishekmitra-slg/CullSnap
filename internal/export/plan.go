package export

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"cullsnap/internal/shots"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Options choose which files of a shot come along with a picked photo.
type Options = model.ExportOptions

// DefaultOptions keeps a photo's edits and motion with it. RAW files are left out
// because they are large and often not wanted next to a finished JPEG.
func DefaultOptions() Options {
	return Options{Sidecars: true, LiveVideo: true}
}

// unit is what arrives in the destination together or not at all: the files of one
// shot that are to be exported.
type unit struct {
	picked []model.Photo // the picked files among them
	files  []string
	err    error // why the files of the shot could not be determined
	// still holds the photo files of a Live Photo whose video is exported on its
	// own, so that both get the same date in their names.
	still []string
}

// trim returns the picked entry of path, which says whether to trim it.
func (u *unit) trim(path string) model.Photo {
	for i := range u.picked {
		if filepath.Clean(u.picked[i].Path) == path {
			return u.picked[i]
		}
	}
	return model.Photo{Path: path}
}

func (u *unit) add(paths ...string) {
	for _, path := range paths {
		if !slices.Contains(u.files, path) {
			u.files = append(u.files, path)
		}
	}
}

// folders is what the folders of the picked photos say about their shots.
type folders struct {
	shotOf     map[string]*shots.Shot // by each photo file of a shot
	liveOwner  map[string]*shots.Shot // by the video of a Live Photo
	videoEdits map[string][]string    // by a video that is not part of a Live Photo
	unreadable map[string]error       // by folder
}

func isVideo(path string) bool {
	return raw.IsVideoExt(filepath.Ext(path))
}

// plan turns the picked files into the units to export, in the order of the picks.
// The only error is that ctx ended.
func plan(ctx context.Context, photos []model.Photo, options Options) ([]*unit, error) {
	found, err := readFolders(ctx, photos)
	if err != nil {
		return nil, err
	}

	units := make([]*unit, 0, len(photos))
	byShot := make(map[*shots.Shot]*unit)
	seen := make(map[string]bool, len(photos))
	var videos []model.Photo
	// Photos come first, so that a picked video can join the Live Photo it is part of.
	for i := range photos {
		p := photos[i]
		path := filepath.Clean(p.Path)
		if seen[path] {
			continue
		}
		seen[path] = true
		if isVideo(path) {
			videos = append(videos, p)
			continue
		}
		shot := found.shotOf[path]
		u := byShot[shot]
		if u == nil {
			u = &unit{err: found.unreadable[filepath.Dir(path)]}
			units = append(units, u)
			if shot != nil {
				byShot[shot] = u
			}
		}
		u.picked = append(u.picked, p)
		u.add(path)
	}
	for shot, u := range byShot {
		u.addCompanions(shot, options)
	}

	for i := range videos {
		p := videos[i]
		path := filepath.Clean(p.Path)
		if u := byShot[found.liveOwner[path]]; u != nil && slices.Contains(u.files, path) {
			u.picked = append(u.picked, p)
			continue
		}
		u := &unit{picked: []model.Photo{p}, files: []string{path}, err: found.unreadable[filepath.Dir(path)]}
		if owner := found.liveOwner[path]; owner != nil {
			u.still = stillsOf(owner, byShot[owner])
		}
		if options.Sidecars {
			u.add(found.videoEdits[path]...)
			// The edits of a Live Photo's video that is picked without its photo.
			if owner := found.liveOwner[path]; owner != nil {
				u.add(editsOf(owner.Sidecars, path)...)
			}
		}
		units = append(units, u)
	}

	logger.Log.Debug("export: planned", "picked", len(photos), "shots", len(units), "options", options)
	return units, nil
}

// stillsOf returns the files that say when a Live Photo was taken, in the order in
// which its still is dated: what is exported of it, else its pictures, RAW last.
func stillsOf(owner *shots.Shot, exported *unit) []string {
	if exported != nil {
		return slices.Concat(exported.pickedPaths(), exported.files)
	}
	files := slices.Clone(owner.PhotoFiles())
	slices.SortStableFunc(files, func(a, b string) int {
		rank := func(path string) int {
			if raw.IsRAWExt(filepath.Ext(path)) {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	return files
}

func (u *unit) pickedPaths() []string {
	paths := make([]string, 0, len(u.picked))
	for i := range u.picked {
		paths = append(paths, u.picked[i].Path)
	}
	return paths
}

// addCompanions adds the files of shot that belong to the picked ones.
func (u *unit) addCompanions(shot *shots.Shot, options Options) {
	isRAW := func(path string) bool { return raw.IsRAWExt(filepath.Ext(path)) }
	isStill := func(path string) bool {
		ext := filepath.Ext(path)
		return raw.IsJPEGExt(ext) || raw.IsHEICExt(ext)
	}
	hasStill := slices.ContainsFunc(u.files, isStill)
	if options.RAW && hasStill {
		for _, file := range shot.PhotoFiles() {
			if isRAW(file) {
				u.add(file)
			}
		}
	}
	// A Live Photo's video belongs to its still, not to a RAW file of the same shot.
	if options.LiveVideo && hasStill {
		u.add(shot.LiveVideos...)
	}
	if !options.Sidecars {
		return
	}
	shotHasRAW := slices.ContainsFunc(shot.PhotoFiles(), isRAW)
	files := slices.Clone(u.files)
	for _, sidecar := range shot.Sidecars {
		if _, ext := raw.SplitShotPath(sidecar); !strings.EqualFold(ext, raw.SidecarExt) {
			// "IMG_1.CR3.xmp" goes wherever IMG_1.CR3 goes.
			file := strings.TrimSuffix(sidecar, filepath.Ext(sidecar))
			if slices.ContainsFunc(files, func(f string) bool { return strings.EqualFold(f, file) }) {
				u.add(sidecar)
			}
			continue
		}
		// "IMG_1.xmp" holds the edits of the RAW file if the shot has one.
		if !shotHasRAW || slices.ContainsFunc(files, isRAW) {
			u.add(sidecar)
		}
	}
}

// editsOf returns the sidecars that are named after file, as in "IMG_1.MOV.xmp".
func editsOf(sidecars []string, file string) []string {
	var named []string
	for _, sidecar := range sidecars {
		if strings.EqualFold(strings.TrimSuffix(sidecar, filepath.Ext(sidecar)), file) {
			named = append(named, sidecar)
		}
	}
	return named
}

// count adds the files of the unit to contents and returns their size together.
func (u *unit) count(contents *model.ExportContents) (size int64) {
	for _, path := range u.files {
		kind := &contents.RAWs
		switch {
		case slices.ContainsFunc(u.picked, func(p model.Photo) bool { return filepath.Clean(p.Path) == path }):
			kind = &contents.Picked
		case raw.IsSidecar(path):
			kind = &contents.Sidecars
		case isVideo(path):
			kind = &contents.LiveVideos
		}
		kind.Files++
		// A file that cannot be read counts without a size: the export reports it.
		if info, err := os.Stat(path); err == nil {
			kind.Bytes += info.Size()
			size += info.Size()
		}
	}
	return size
}

// Estimate returns what an export of photos with these options would write, without
// writing anything. A trimmed video counts with its full size.
func Estimate(ctx context.Context, photos []model.Photo, options Options) (model.ExportContents, error) {
	var contents model.ExportContents
	units, err := plan(ctx, photos, options)
	if err != nil {
		return contents, fmt.Errorf("failed to estimate the export: %w", err)
	}
	for _, u := range units {
		u.count(&contents)
	}
	return contents, nil
}

// readFolders lists each folder of a picked file once and groups the files that
// share a name with a picked one. Other files cannot belong to a picked shot, and
// leaving them out saves reading them.
func readFolders(ctx context.Context, photos []model.Photo) (*folders, error) {
	wanted := make(map[raw.ShotKey]bool, len(photos))
	var dirs []string
	for i := range photos {
		path := filepath.Clean(photos[i].Path)
		wanted[raw.ShotKeyOf(path)] = true
		if dir := filepath.Dir(path); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}

	found := &folders{
		shotOf:     make(map[string]*shots.Shot),
		liveOwner:  make(map[string]*shots.Shot),
		videoEdits: make(map[string][]string),
		unreadable: make(map[string]error),
	}
	var images, sidecars, videos, others []string
	extensions := raw.ImageExtensions()
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			// Exporting the photo alone could silently leave its edits behind.
			found.unreadable[dir] = fmt.Errorf("failed to look for the files that belong to this photo: %w", err)
			logger.Log.Warn("export: could not list folder", "path", dir, "error", err)
			continue
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() || scanner.IsHidden(dir, path) || !wanted[raw.ShotKeyOf(path)] {
				continue
			}
			switch ext := filepath.Ext(path); {
			case extensions[strings.ToLower(ext)]:
				images = append(images, path)
			case raw.IsSidecar(path):
				sidecars = append(sidecars, path)
			case isVideo(path):
				videos = append(videos, path)
			default:
				others = append(others, path)
			}
		}
	}

	grouped, err := shots.Group(ctx, images, sidecars, slices.Concat(videos, others))
	if err != nil {
		return nil, fmt.Errorf("failed to find the files of the picked photos: %w", err)
	}
	for _, shot := range grouped {
		for _, file := range shot.PhotoFiles() {
			found.shotOf[file] = shot
		}
		for _, video := range shot.LiveVideos {
			found.liveOwner[video] = shot
		}
	}

	// shots.Group only gives edit files to photos, so the other videos are grouped a
	// second time in that role.
	var plain, live []string
	for _, video := range videos {
		if found.liveOwner[video] == nil {
			plain = append(plain, video)
		} else {
			live = append(live, video)
		}
	}
	if len(plain) == 0 || len(sidecars) == 0 {
		return found, nil
	}
	grouped, err = shots.Group(ctx, slices.Concat(images, plain), sidecars, slices.Concat(live, others))
	if err != nil {
		return nil, fmt.Errorf("failed to find the edit files of the picked videos: %w", err)
	}
	for _, shot := range grouped {
		if isVideo(shot.Photo) {
			found.videoEdits[shot.Photo] = shot.Sidecars
		}
	}
	return found, nil
}
