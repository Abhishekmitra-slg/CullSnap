// Package moves moves the person's photos aside and brings them back: the
// rejects, and the duplicates that a search for similar shots proposes. Nothing
// is deleted. Every file of a shot goes together, and each move is recorded
// before it happens, so that it can be undone after a crash or a restart.
package moves

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/jobs"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/work"
	"path/filepath"
	"sync"
	"time"
)

// The kinds of job of this package. The window names and orders them.
const (
	JobDuplicates    = "duplicates"
	JobDuplicateMove = "duplicate-move"
	JobDuplicateUndo = "duplicate-undo"
	JobRejects       = "rejects"
	JobRejectsUndo   = "rejects-undo"
)

const unitPhotos = "photos"

// Store is what the service needs of the database.
type Store interface {
	Person() (trace.By, error)
	AddRecent(path string) error
	FlagsOf(paths []string) (map[string]storage.Flag, error)
	GetRejectedInDirectory(dirPath string) ([]string, error)
	RejectedAt(path string) (time.Time, error)
	GetRatingsInDirectory(dirPath string) (map[string]int, error)
	HasMarks(path string) (bool, error)
	CarryMarks(from, to, sessionID string, since time.Time) error
	ClearMarks(by trace.By, path string, batchID int64) error
	MovePhotoData(oldPath, newPath string, markedBefore time.Time) error
	RecordMove(by trace.By, kind storage.MoveKind, batchID int64, sessionID, originalPath, movedPath string, size int64) (int64, error)
	EndMove(by trace.By, id int64, end storage.MoveEnd, at string) error
	SetDuplicateRestorePath(id int64, restorePath string) error
	GetLastMoves(kind storage.MoveKind, sessionID string) ([]storage.DuplicateMove, error)
	GetLastDuplicateMoves(sessionID string) ([]storage.DuplicateMove, error)
	MovedFrom(sessionID string) (map[string][]storage.DuplicateMove, error)
	SimilarFiles(dir string) ([]storage.SimilarFile, error)
	ReplaceSimilarGroups(dir string, files []storage.SimilarFile) error
	SetSimilarKeep(by trace.By, dir string, keep map[string]bool) error
}

// RatingWriter is what a move needs of the rating files. The .xmp files move
// with their photos, so they have to hold the latest stars first, and nothing
// is moved on a drive that does not answer.
type RatingWriter interface {
	WriteWaiting(ctx context.Context)
	DriveStalled(dir string) bool
}

// Deps is what the service is built from.
type Deps struct {
	Store   Store
	Ratings RatingWriter
	Locks   *photofiles.Locks
	Jobs    *jobs.List
	Host    *work.Host
	// ThumbDir returns the folder of the cached thumbnails, or "" without one. It
	// is a function because the cache is opened after the service is built.
	ThumbDir func() string
	// KeeperScores returns how the search asks for AI scores, or nil when the
	// person has AI scoring off or it cannot run. This package knows no AI.
	KeeperScores func() dedupe.AIScoreFunc
}

// Service moves photos aside and back.
type Service struct {
	store        Store
	ratings      RatingWriter
	locks        *photofiles.Locks
	jobs         *jobs.List
	host         *work.Host
	thumbDir     func() string
	keeperScores func() dedupe.AIScoreFunc

	similarKeepMu sync.Mutex // one choice of the photo that stays at a time
	rejectsMu     sync.Mutex
	rejectsPlans  []rejectsPlan // latest PlanRejects results, guarded by rejectsMu
}

// New returns the service. Every field of d has to be set.
func New(d Deps) *Service {
	return &Service{
		store: d.Store, ratings: d.Ratings, locks: d.Locks, jobs: d.Jobs, host: d.Host,
		thumbDir: d.ThumbDir, keeperScores: d.KeeperScores,
	}
}

// listedJob starts a job of this package. Stopping the job cancels the returned
// context, and progress reports to the job as well as to the window. The context
// lives until the run ends, which cancels its parent.
func (s *Service) listedJob(parent context.Context, kind, dir, event string) (context.Context, func(current, total int, message string), *jobs.Handle) {
	ctx, cancel := context.WithCancel(parent)
	job := s.jobs.Start(kind, filepath.Clean(dir), unitPhotos, cancel)
	return ctx, func(current, total int, message string) {
		job.Progress(int64(current), int64(total), message)
		s.host.Emit(event, map[string]interface{}{"current": current, "total": total, "message": message})
	}, job
}

// endMove takes a move out of the journal and records how it ended, as the
// person's doing.
func (s *Service) endMove(id int64, end storage.MoveEnd, at string) error {
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	return s.store.EndMove(by, id, end, at)
}

// clearMarks drops the marks of a photo that is gone.
func (s *Service) clearMarks(path string, batchID int64) error {
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	return s.store.ClearMarks(by, path, batchID)
}
