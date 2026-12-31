package app

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SimilarShot is one photo of a group of similar shots.
type SimilarShot struct {
	DuplicateShot
	Keep bool `json:"keep"` // it is meant to stay when the others are moved
}

// SimilarGroup is a group of similar shots as it is on disk now.
type SimilarGroup struct {
	Shots []SimilarShot `json:"shots"`
}

// GetSimilarGroups returns the groups that the last search of dirPath found,
// without searching again. Photos that have changed or are gone are left out, and
// so is a group with one photo left. Nothing is deleted for that: the photos are
// back in their group after an undo, or when their drive is plugged in again.
func (a *App) GetSimilarGroups(dirPath string) (_ []SimilarGroup, err error) {
	ctx, end, err := a.begin("similar shots")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	groups, err := a.similarGroups(ctx, filepath.Clean(dirPath))
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return []SimilarGroup{}, nil
	}
	return groups, nil
}

// SetSimilarKeep says whether the photo that photoPath belongs to stays when the
// others of its group are moved. One photo of every group always stays.
func (a *App) SetSimilarKeep(dirPath, photoPath string, keep bool) (err error) {
	ctx, end, err := a.begin("choice of the photo that stays")
	if err != nil {
		return err
	}
	defer end(&err)
	// Two choices at once could together leave a group without a photo that stays.
	a.similarKeepMu.Lock()
	defer a.similarKeepMu.Unlock()

	dir := filepath.Clean(dirPath)
	groups, err := a.similarGroups(ctx, dir)
	if err != nil {
		return err
	}
	for _, g := range groups {
		for i := range g.Shots {
			if !slices.ContainsFunc(g.Shots[i].Files, func(p model.Photo) bool { return p.Path == photoPath }) {
				continue
			}
			g.Shots[i].Keep = keep
			if !slices.ContainsFunc(g.Shots, func(s SimilarShot) bool { return s.Keep }) {
				return errors.New("one photo of a group has to stay")
			}
			// All of the group, so that a choice that was only implied is kept.
			chosen := map[string]bool{}
			for j := range g.Shots {
				for k := range g.Shots[j].Files {
					chosen[g.Shots[j].Files[k].Path] = g.Shots[j].Keep
				}
			}
			return a.store.SetSimilarKeep(dir, chosen)
		}
	}
	return errors.New("the photo is not in a group of similar shots")
}

// saveSimilarGroups stores what a search of dir found.
func (a *App) saveSimilarGroups(dir string, groups []DuplicateGroup) error {
	var rows []storage.SimilarFile
	for g := range groups {
		add := func(shot *DuplicateShot, keep bool) {
			for i := range shot.Files {
				info, err := os.Stat(shot.Files[i].Path)
				if err != nil {
					// Without its size and date the photo is left out of its group.
					logger.Log.Warn("similar: photo not stored", "path", shot.Files[i].Path, "error", err)
					continue
				}
				rows = append(rows, storage.SimilarFile{
					Group: g, Path: shot.Files[i].Path, Keep: keep,
					Size: info.Size(), Modified: info.ModTime().UnixNano(),
				})
			}
		}
		add(&groups[g].Keep, true)
		for i := range groups[g].Duplicates {
			add(&groups[g].Duplicates[i], false)
		}
	}
	return a.store.ReplaceSimilarGroups(dir, rows)
}

// similarGroups compares the stored groups of dir with the files on disk.
func (a *App) similarGroups(ctx context.Context, dir string) ([]SimilarGroup, error) {
	rows, err := a.store.SimilarFiles(dir)
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	// Which photo each file belongs to now, and which edit files go with it.
	photoOf := map[string]*dedupe.PhotoInfo{}
	listed := map[string]bool{}
	for _, row := range rows {
		folder := filepath.Dir(row.Path)
		// The database is not where a move gets permission to leave the folder.
		if rel, err := filepath.Rel(dir, folder); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if listed[folder] {
			continue
		}
		listed[folder] = true
		photos, err := dedupe.PhotosInFolder(ctx, dir, folder)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, photo := range photos {
			for _, path := range photo.PhotoFiles() {
				photoOf[path] = photo
			}
		}
	}

	unchanged := map[string]model.Photo{}
	for _, row := range rows {
		info, err := os.Stat(row.Path)
		if err != nil || info.Size() != row.Size || info.ModTime().UnixNano() != row.Modified || photoOf[row.Path] == nil {
			continue
		}
		unchanged[row.Path] = model.Photo{Path: row.Path, Size: row.Size, TakenAt: info.ModTime()}
	}

	var groups []SimilarGroup
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].Group == rows[start].Group {
			end++
		}
		if group := groupOf(rows[start:end], photoOf, unchanged); len(group.Shots) > 1 {
			groups = append(groups, group)
		}
		start = end
	}
	logger.Log.Debug("similar: stored groups read", "path", dir, "files", len(rows), "groups", len(groups))
	return groups, nil
}

// groupOf builds one group from its stored files. A photo is only in it if all its
// files are there as the search saw them: a RAW that arrived later, say, would
// move along without ever having been shown.
func groupOf(rows []storage.SimilarFile, photoOf map[string]*dedupe.PhotoInfo, unchanged map[string]model.Photo) SimilarGroup {
	stored := map[string]bool{}
	for _, row := range rows {
		if _, ok := unchanged[row.Path]; ok {
			stored[row.Path] = true
		}
	}
	var group SimilarGroup
	seen := map[*dedupe.PhotoInfo]bool{}
	kept := false
	for _, row := range rows {
		photo := photoOf[row.Path]
		if !stored[row.Path] || seen[photo] {
			continue
		}
		seen[photo] = true
		files := photo.PhotoFiles()
		if slices.ContainsFunc(files, func(path string) bool { return !stored[path] }) {
			continue
		}
		shot := SimilarShot{Keep: row.Keep, DuplicateShot: DuplicateShot{Sidecars: append([]string{}, photo.Sidecars...)}}
		for _, path := range files {
			shot.Files = append(shot.Files, describeSimilar(unchanged[path], files))
		}
		kept = kept || shot.Keep
		group.Shots = append(group.Shots, shot)
	}
	// The photo that was to stay may be gone.
	if !kept && len(group.Shots) > 0 {
		group.Shots[0].Keep = true
	}
	return group
}

// describeSimilar adds what the window shows about a RAW and its JPEG. Capture
// times come from GetPhotoInfo, as for every photo.
func describeSimilar(photo model.Photo, files []string) model.Photo {
	ext := filepath.Ext(photo.Path)
	if raw.IsRAWExt(ext) {
		photo.IsRAW = true
		photo.RAWFormat = strings.ToUpper(strings.TrimPrefix(ext, "."))
	}
	for _, other := range files {
		switch {
		case other == photo.Path:
		case photo.IsRAW && raw.IsJPEGExt(filepath.Ext(other)):
			photo.CompanionPath = other
		case raw.IsJPEGExt(ext) && raw.IsRAWExt(filepath.Ext(other)):
			photo.CompanionPath, photo.IsRAWCompanion = other, true
		}
	}
	return photo
}

// selectSimilar turns the files that the person confirmed into the photos to move,
// each with all its files. It takes only files of the stored groups that are still
// as the search saw them, and leaves one photo of every group behind: Wails
// exposes the move to the whole page, so it checks this itself.
func (a *App) selectSimilar(ctx context.Context, dir string, paths []string) ([][]string, error) {
	if len(paths) == 0 {
		return nil, errors.New("no photos were chosen to move")
	}
	groups, err := a.similarGroups(ctx, dir)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, errors.New("the search for similar shots is out of date, search again")
	}
	type place struct{ group, shot int }
	placeOf := map[string]place{}
	for g := range groups {
		for s := range groups[g].Shots {
			shot := &groups[g].Shots[s]
			for i := range shot.Files {
				placeOf[shot.Files[i].Path] = place{g, s}
			}
			for _, sidecar := range shot.Sidecars {
				placeOf[sidecar] = place{g, s}
			}
		}
	}

	requested := map[string]bool{}
	for _, path := range paths {
		if _, ok := placeOf[path]; !ok {
			return nil, fmt.Errorf("failed to move %s: it is in no group of similar shots, or it changed since the search", path)
		}
		requested[path] = true
	}

	var selected [][]string
	moving := map[place]bool{}
	leaving := make([]int, len(groups))
	for _, path := range paths {
		at := placeOf[path]
		if moving[at] {
			continue
		}
		moving[at] = true
		leaving[at.group]++
		shot := &groups[at.group].Shots[at.shot]
		files := make([]string, 0, len(shot.Files)+len(shot.Sidecars))
		for i := range shot.Files {
			if !requested[shot.Files[i].Path] {
				return nil, fmt.Errorf("failed to move %s: it belongs together with %s", path, shot.Files[i].Path)
			}
			files = append(files, shot.Files[i].Path)
		}
		selected = append(selected, append(files, shot.Sidecars...))
	}
	for g := range groups {
		if leaving[g] == len(groups[g].Shots) {
			return nil, fmt.Errorf("failed to move: one photo of each group has to stay, and all of the group of %s were chosen", groups[g].Shots[0].Files[0].Path)
		}
	}
	return selected, nil
}
