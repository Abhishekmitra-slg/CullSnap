package moves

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
	Shots  []SimilarShot `json:"shots"`
	chosen bool          // the person has said which of them stay
	key    string        // the first file stored for it: the numbers start over with every search
}

// SimilarGroups returns the groups that the last search of dirPath found,
// without searching again. Photos that have changed or are gone are left out, and
// so is a group with one photo left. Nothing is deleted for that: the photos are
// back in their group after an undo, or when their drive is plugged in again.
func (s *Service) SimilarGroups(ctx context.Context, dirPath string) ([]SimilarGroup, error) {
	groups, err := s.similarGroups(ctx, filepath.Clean(dirPath))
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return []SimilarGroup{}, nil
	}
	return groups, nil
}

// Key names a group for as long as its stored files stay the same: the numbers
// of the groups start over with every search.
func (g *SimilarGroup) Key() string { return g.key }

// SetSimilarKeep says whether the photo that photoPath belongs to stays when the
// others of its group are moved. One photo of every group always stays.
func (s *Service) SetSimilarKeep(ctx context.Context, dirPath, photoPath string, keep bool) error {
	// Two choices at once could together leave a group without a photo that stays.
	s.similarKeepMu.Lock()
	defer s.similarKeepMu.Unlock()

	dir := filepath.Clean(dirPath)
	groups, err := s.similarGroups(ctx, dir)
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
			by, err := s.store.Person()
			if err != nil {
				return err
			}
			return s.store.SetSimilarKeep(by, dir, chosen)
		}
	}
	return errors.New("the photo is not in a group of similar shots")
}

// saveSimilarGroups stores what a search of dir found.
func (s *Service) saveSimilarGroups(dir string, groups []DuplicateGroup) error {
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
					Group: g, Path: shot.Files[i].Path, Keep: keep, Reason: shot.Reason,
					Size: info.Size(), Modified: info.ModTime().UnixNano(),
				})
			}
		}
		add(&groups[g].Keep, true)
		for i := range groups[g].Duplicates {
			add(&groups[g].Duplicates[i], false)
		}
	}
	return s.store.ReplaceSimilarGroups(dir, rows)
}

// similarGroups compares the stored groups of dir with the files on disk.
func (s *Service) similarGroups(ctx context.Context, dir string) ([]SimilarGroup, error) {
	rows, err := s.store.SimilarFiles(dir)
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

	flags, ratings, err := s.similarMarks(dir, rows, photoOf)
	if err != nil {
		return nil, err
	}

	var groups []SimilarGroup
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].Group == rows[start].Group {
			end++
		}
		if group := groupOf(rows[start:end], photoOf, unchanged); len(group.Shots) > 1 {
			group.key = rows[start].Path
			preferMarked(&group, flags, ratings)
			groups = append(groups, group)
		}
		start = end
	}
	logger.Log.Debug("similar: stored groups read", "path", dir, "files", len(rows), "groups", len(groups))
	return groups, nil
}

// similarMarks reads the picks, rejects and stars of the stored files and of what
// goes with them, as a Live Photo's video can be marked on its own.
func (s *Service) similarMarks(dir string, rows []storage.SimilarFile, photoOf map[string]*dedupe.PhotoInfo) (map[string]storage.Flag, map[string]int, error) {
	paths := make([]string, 0, len(rows))
	for i := range rows {
		paths = append(paths, rows[i].Path)
		if photo := photoOf[rows[i].Path]; photo != nil {
			paths = append(paths, photo.Sidecars...)
		}
	}
	flags, err := s.store.FlagsOf(paths)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read the marks of the similar shots: %w", err)
	}
	ratings, err := s.store.GetRatingsInDirectory(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read the stars of the similar shots: %w", err)
	}
	return flags, ratings, nil
}

// Said of the suggested photo when the person's own mark puts it first.
const (
	reasonPick  = "Your pick"
	reasonStars = "Your stars"
)

// pickRank puts any picked photo above any number of stars.
const pickRank = 10

// preferMarked lets the person's picks and stars count before what the search
// measured. A picked or starred photo always stays, the best marked one is the
// one suggested, and while the person has not chosen otherwise the unmarked ones
// are the ones to move. It is done on every read, as marks change after a search.
func preferMarked(group *SimilarGroup, flags map[string]storage.Flag, ratings map[string]int) {
	ranks := make([]int, len(group.Shots))
	best := 0
	for i := range group.Shots {
		stars, picked, rejected := 0, false, false
		for j := range group.Shots[i].Files {
			file := &group.Shots[i].Files[j]
			stars = max(stars, ratings[file.Path])
			picked = picked || flags[file.Path] == storage.FlagPick
			rejected = rejected || flags[file.Path] == storage.FlagReject
		}
		for _, path := range group.Shots[i].Sidecars {
			stars = max(stars, ratings[path])
			picked = picked || flags[path] == storage.FlagPick
		}
		switch {
		case rejected:
		case picked:
			ranks[i] = pickRank + stars
		default:
			ranks[i] = stars
		}
		best = max(best, ranks[i])
	}
	if best == 0 {
		return
	}

	// Among equals the search's own choice stays the suggestion, with its reason.
	suggested := slices.Index(ranks, best)
	for i := range group.Shots {
		if ranks[i] == best && group.Shots[i].Reason != "" {
			suggested = i
		}
	}
	reason := group.Shots[suggested].Reason
	if reason == "" {
		reason = reasonStars
		if best >= pickRank {
			reason = reasonPick
		}
	}
	for i := range group.Shots {
		shot := &group.Shots[i]
		shot.Keep = ranks[i] > 0 || (group.chosen && shot.Keep)
		shot.Reason = ""
	}
	group.Shots[suggested].Reason = reason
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
		group.chosen = group.chosen || row.Chosen
		photo := photoOf[row.Path]
		if !stored[row.Path] || seen[photo] {
			continue
		}
		seen[photo] = true
		files := photo.PhotoFiles()
		if slices.ContainsFunc(files, func(path string) bool { return !stored[path] }) {
			continue
		}
		shot := SimilarShot{Keep: row.Keep, DuplicateShot: DuplicateShot{Sidecars: append([]string{}, photo.Sidecars...), Reason: row.Reason}}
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
// as the search saw them, and none that is meant to stay. One photo of every
// group always is, so a group can never be emptied: Wails exposes the move to the
// whole page, so this is checked here.
func (s *Service) selectSimilar(ctx context.Context, dir string, paths []string) ([][]string, error) {
	if len(paths) == 0 {
		return nil, errors.New("no photos were chosen to move")
	}
	groups, err := s.similarGroups(ctx, dir)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, errors.New("the search for similar shots is out of date, search again")
	}
	type place struct{ group, shot int }
	placeOf := map[string]place{}
	for g := range groups {
		for n := range groups[g].Shots {
			shot := &groups[g].Shots[n]
			for i := range shot.Files {
				placeOf[shot.Files[i].Path] = place{g, n}
			}
			for _, sidecar := range shot.Sidecars {
				placeOf[sidecar] = place{g, n}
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
	for _, path := range paths {
		at := placeOf[path]
		if moving[at] {
			continue
		}
		moving[at] = true
		shot := &groups[at.group].Shots[at.shot]
		if shot.Keep {
			return nil, fmt.Errorf("failed to move %s: it is meant to stay, one photo of every group has to stay", path)
		}
		files := make([]string, 0, len(shot.Files)+len(shot.Sidecars))
		for i := range shot.Files {
			if !requested[shot.Files[i].Path] {
				return nil, fmt.Errorf("failed to move %s: it belongs together with %s", path, shot.Files[i].Path)
			}
			files = append(files, shot.Files[i].Path)
		}
		selected = append(selected, append(files, shot.Sidecars...))
	}
	return selected, nil
}
