// Package shoot lists the photos of an opened folder as the person sees them,
// for callers that have no window to do it: assistants and connected programs.
package shoot

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/scanner"
	"cullsnap/internal/storage"
	"fmt"
)

// timeLayout is a local time which sorts as text, as the window gets it.
const timeLayout = "2006-01-02T15:04:05.000"

// Store is what the service needs of the database.
type Store interface {
	GetSelections(sessionID string) (map[string]bool, error)
	GetRejectedInDirectory(dirPath string) ([]string, error)
	GetExportedInDirectory(dirPath string) (map[string]bool, error)
	GetRatingsInDirectory(dirPath string) (map[string]int, error)
	PhotoInfosBelow(dir string) (map[string]storage.PhotoInfo, error)
}

// Deps is what a Service works with.
type Deps struct {
	Store Store
}

// Service answers questions about an opened folder.
type Service struct {
	store Store
}

// New returns a service.
func New(d Deps) *Service {
	return &Service{store: d.Store}
}

// Photo is what the window shows as one: a file, and the RAW that belongs to it.
type Photo struct {
	Shown string   // the file that stands for it
	Files []string // every file a mark is written to, Shown first
	// TakenAt is a local time such as "2026-05-01T14:03:09.250", which sorts as
	// text. DateFromFile says that it is the date of the file, because the photo
	// has no capture time or it has not been read yet.
	TakenAt      string
	DateFromFile bool
	Size         int64 // of Shown
	// Width and Height are of Shown, upright; 0 until the window has read them.
	Width, Height int
	Video         bool
	Picked        bool
	Rejected      bool
	Exported      bool
	Stars         int
}

// Index is the photos of one folder and the folders below it.
type Index struct {
	Dir        string
	Photos     []Photo // in the order of the window's list
	Unreadable int     // entries that could not be read and are therefore missing
}

// Index lists the photos of an opened folder, with their marks. With pairs, a
// RAW and its JPEG or HEIC are one photo; whether they are is a choice of the
// window's layout, so the caller says.
//
// It reads no photo: a capture time that the window has not read yet shows as
// the date of the file.
func (s *Service) Index(ctx context.Context, dir string, pairs bool) (*Index, error) {
	var files []model.Photo
	summary, err := scanner.ScanDirectoryStreamSummary(ctx, dir, 500, func(batch []model.Photo, _ bool) {
		files = append(files, batch...)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list the photos: %w", err)
	}
	marked, err := s.marksBelow(dir)
	if err != nil {
		return nil, err
	}
	infos, err := s.store.PhotoInfosBelow(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the capture times: %w", err)
	}

	raws := map[string]string{}
	if pairs {
		paths := make([]string, len(files))
		for i := range files {
			paths[i] = files[i].Path
		}
		raws = pairShots(paths)
	}
	hidden := make(map[string]bool, len(raws))
	for _, partner := range raws {
		hidden[partner] = true
	}

	index := &Index{Dir: dir, Photos: make([]Photo, 0, len(files)-len(hidden)), Unreadable: summary.Unreadable}
	for i := range files {
		file := &files[i]
		if hidden[file.Path] {
			continue
		}
		photo := Photo{Shown: file.Path, Files: []string{file.Path}, Size: file.Size, Video: file.IsVideo}
		carried := marked(file.Path)
		if partner, ok := raws[file.Path]; ok {
			photo.Files = append(photo.Files, partner)
			carried = pairMarks(carried, marked(partner))
		}
		photo.Picked, photo.Rejected, photo.Exported, photo.Stars = carried.Picked, carried.Rejected, carried.Exported, carried.Stars
		info, read := infos[file.Path]
		read = read && info.Describes(file.Size, file.TakenAt)
		if read {
			photo.Width, photo.Height = info.Width, info.Height
		}
		if read && info.TakenAt != "" {
			photo.TakenAt = info.TakenAt
		} else {
			// The scanner puts the date of the file into TakenAt.
			photo.TakenAt, photo.DateFromFile = file.TakenAt.Format(timeLayout), true
		}
		index.Photos = append(index.Photos, photo)
	}
	logger.Log.Debug("shoot: listed a folder", "files", len(files), "photos", len(index.Photos))
	return index, nil
}

// marksBelow reads the marks of a folder at once and returns them by file.
func (s *Service) marksBelow(dir string) (func(path string) marks, error) {
	// The folder that is open is also what picks are filed under.
	picked, err := s.store.GetSelections(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the picks: %w", err)
	}
	rejected, err := s.store.GetRejectedInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the rejects: %w", err)
	}
	isRejected := make(map[string]bool, len(rejected))
	for _, path := range rejected {
		isRejected[path] = true
	}
	exported, err := s.store.GetExportedInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load what was exported: %w", err)
	}
	stars, err := s.store.GetRatingsInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load the ratings: %w", err)
	}
	return func(path string) marks {
		return marks{
			Picked:   picked[path],
			Rejected: isRejected[path],
			Exported: exported[path],
			Stars:    stars[path],
		}
	}, nil
}
