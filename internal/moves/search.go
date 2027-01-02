package moves

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// DedupeResult describes proposed moves: no file has moved yet.
type DedupeResult struct {
	UniquePhotos    []model.Photo    `json:"uniquePhotos"`
	DuplicateGroups []DuplicateGroup `json:"duplicateGroups"`
	NotCompared     int              `json:"notCompared"`
}

// DuplicateGroup is the photo that stays and the ones proposed for moving.
type DuplicateGroup struct {
	Keep       DuplicateShot   `json:"keep"`
	Duplicates []DuplicateShot `json:"duplicates"`
}

// DuplicateShot is one photo with all its files, which stay or move together.
type DuplicateShot struct {
	Files    []model.Photo `json:"files"`
	Sidecars []string      `json:"sidecars"`
	Reason   string        `json:"reason"` // why the search would keep this photo, empty for the others
}

// DedupStatus describes the existing dedup results of a directory.
type DedupStatus struct {
	HasDuplicates  bool          `json:"hasDuplicates"`
	DuplicateCount int           `json:"duplicateCount"`
	Duplicates     []model.Photo `json:"duplicates"`
	UndoCount      int           `json:"undoCount"`
}

// Status returns what is in dirPath's "duplicates" folder, to show earlier
// results without searching again.
func (s *Service) Status(dirPath string) (*DedupStatus, error) {
	undoable, err := s.store.GetLastDuplicateMoves(filepath.Clean(dirPath))
	if err != nil {
		return nil, fmt.Errorf("failed to check for undoable moves: %w", err)
	}

	dupeDir := filepath.Join(dirPath, dedupe.DuplicatesDirName)
	info, err := os.Stat(dupeDir)
	if err != nil || !info.IsDir() {
		return &DedupStatus{UndoCount: len(undoable)}, nil
	}

	var duplicates []model.Photo
	entries, err := os.ReadDir(dupeDir)
	if err != nil {
		return &DedupStatus{UndoCount: len(undoable)}, nil
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		isImage := raw.ImageExtensions()[ext]
		if isImage {
			fInfo, err := entry.Info()
			if err != nil {
				continue
			}
			p := model.Photo{
				Path:    filepath.Join(dupeDir, entry.Name()),
				Size:    fInfo.Size(),
				TakenAt: fInfo.ModTime(),
			}
			if date, valid := dedupe.ExtractDateTaken(p.Path); valid {
				p.TakenAt = date
			}
			duplicates = append(duplicates, p)
		}
	}

	return &DedupStatus{
		HasDuplicates:  len(duplicates) > 0,
		DuplicateCount: len(duplicates),
		Duplicates:     duplicates,
		UndoCount:      len(undoable),
	}, nil
}

// FindDuplicates returns the moves it proposes and moves nothing: the user
// reviews them and MoveDuplicates carries them out.
func (s *Service) FindDuplicates(appCtx context.Context, path string, similarityThreshold int) (_ *DedupeResult, err error) {
	ctx, finish, err := s.locks.StartRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := s.listedJob(ctx, JobDuplicates, path, "dedupe-progress")
	defer job.Finish(ctx, &err)
	// Here and not in the search itself: the recent folders are the ones the
	// person opened, and a program may be allowed into exactly those.
	_ = s.store.AddRecent(path)
	return s.findDuplicates(ctx, path, similarityThreshold, progress)
}

func (s *Service) findDuplicates(appCtx context.Context, path string, similarityThreshold int, emitProgress func(current, total int, message string)) (*DedupeResult, error) {
	logger.Log.Info("Scanning directory for duplicates", "path", path)

	if similarityThreshold <= 0 {
		similarityThreshold = 8
	}

	emitProgress(0, 0, "Scanning directory...")
	scannedPhotos, scanErr := scanner.ScanDirectory(path)
	if scanErr != nil {
		logger.Log.Warn("raw: pre-scan failed, proceeding without pairing", "error", scanErr)
		scannedPhotos = nil
	}
	if scannedPhotos != nil {
		scannedPhotos = raw.PairRAWJPEG(scannedPhotos)
	}

	rawMeta := make(map[string]model.Photo)
	for i := range scannedPhotos {
		if scannedPhotos[i].IsRAW || scannedPhotos[i].IsRAWCompanion {
			rawMeta[scannedPhotos[i].Path] = scannedPhotos[i]
		}
	}

	emitProgress(0, len(scannedPhotos), "Extracting photo dates...")
	var dateMu sync.Mutex
	dateCache := make(map[string]time.Time)

	var dateCount int32
	eg := new(errgroup.Group)
	eg.SetLimit(runtime.NumCPU())
	for i := range scannedPhotos {
		photoPath := scannedPhotos[i].Path
		eg.Go(func() error {
			if appCtx.Err() != nil {
				return appCtx.Err()
			}
			_ = safely.Do("photo date", func() error {
				date, valid := dedupe.ExtractDateTaken(photoPath)
				if valid {
					dateMu.Lock()
					dateCache[photoPath] = date
					dateMu.Unlock()
				}
				return nil
			})
			count := atomic.AddInt32(&dateCount, 1)
			if int(count)%10 == 0 || int(count) == len(scannedPhotos) {
				emitProgress(int(count), len(scannedPhotos), "Extracting photo dates...")
			}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	logger.Log.Info("dedup: date extraction complete", "total", len(scannedPhotos), "withDates", len(dateCache))

	thumbnailDir := s.thumbDir()

	groups, err := dedupe.FindDuplicates(appCtx, path, similarityThreshold, thumbnailDir, emitProgress)
	if err != nil {
		return nil, err
	}

	groups, err = dedupe.SelectKeepers(appCtx, groups, similarityThreshold, thumbnailDir, emitProgress, s.keeperScores())
	if err != nil {
		return nil, err
	}

	emitProgress(0, len(groups), "Sorting by date...")
	err = dedupe.SortGroupsByDate(appCtx, groups, dateCache)
	if err != nil {
		return nil, err
	}

	emitProgress(0, 0, "Building results...")
	res := &DedupeResult{
		UniquePhotos:    make([]model.Photo, 0, len(groups)),
		DuplicateGroups: make([]DuplicateGroup, 0),
	}

	describe := func(filePath string) (model.Photo, bool) {
		info, err := os.Stat(filePath)
		if err != nil {
			logger.Log.Warn("dedup: skipping unreadable file", "path", filePath, "error", err)
			return model.Photo{}, false
		}
		date, hasCachedDate := dateCache[filePath]
		if !hasCachedDate {
			date = info.ModTime()
		}
		photo := model.Photo{Path: filePath, Size: info.Size(), TakenAt: date}

		if meta, ok := rawMeta[filePath]; ok {
			photo.IsRAW = meta.IsRAW
			photo.RAWFormat = meta.RAWFormat
			photo.CompanionPath = meta.CompanionPath
			photo.IsRAWCompanion = meta.IsRAWCompanion
		}
		return photo, true
	}

	compared := make(map[string]bool)
	for _, g := range groups {
		for _, p := range g.Photos {
			for _, filePath := range p.PhotoFiles() {
				compared[filePath] = true
			}
		}
	}
	for i := range scannedPhotos {
		if p := &scannedPhotos[i]; !p.IsVideo && !compared[p.Path] {
			logger.Log.Warn("dedup: photo was not compared", "path", p.Path)
			res.NotCompared++
		}
	}

	for _, g := range groups {
		var group DuplicateGroup
		for _, p := range g.Photos {
			shot := DuplicateShot{Sidecars: append([]string{}, p.Sidecars...), Reason: p.KeepReason}
			complete := true
			for _, filePath := range p.PhotoFiles() {
				photo, ok := describe(filePath)
				if !ok {
					complete = false
					continue
				}
				shot.Files = append(shot.Files, photo)
			}
			switch {
			case p.IsUnique:
				res.UniquePhotos = append(res.UniquePhotos, shot.Files...)
				// An unreadable file is no reason to move the others.
				if complete {
					group.Keep = shot
				}
			case complete:
				group.Duplicates = append(group.Duplicates, shot)
			}
		}
		if len(group.Duplicates) == 0 || len(group.Keep.Files) == 0 {
			continue
		}
		res.DuplicateGroups = append(res.DuplicateGroups, group)
	}
	if err := s.saveSearch(appCtx, filepath.Clean(path), res.DuplicateGroups); err != nil {
		return nil, err
	}
	logger.Log.Info("dedup: scan complete", "groups", len(res.DuplicateGroups))

	return res, nil
}
