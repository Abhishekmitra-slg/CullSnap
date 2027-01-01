package moves

import (
	"context"
	"cullsnap/internal/dedupe"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/ratings"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/work"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// App is the service with its database, and what the app does around a move:
// marking photos and rating them. It has the names of the app's methods, so that
// the tests read as calls of the window.
type App struct {
	*Service
	store      *storage.SQLiteStore
	ratings    *ratings.Service
	locks      photofiles.Locks
	jobs       jobs.List
	work       work.Host
	thumbCache *cullImage.ThumbCache
}

// NewApp builds the service as the app does.
func NewApp(store *storage.SQLiteStore) *App {
	a := &App{store: store}
	a.ratings = ratings.New(ratings.Deps{
		Store: store, Locks: &a.locks, Host: &a.work,
		Settings: func() ratings.Settings { return ratings.Settings{} }, // rating files are off, as in a new app
	})
	a.Service = New(Deps{
		Store: store, Ratings: a.ratings, Locks: &a.locks, Jobs: &a.jobs, Host: &a.work,
		ThumbDir: func() string {
			if a.thumbCache == nil {
				return ""
			}
			return a.thumbCache.CacheDir()
		},
		KeeperScores: func() dedupe.AIScoreFunc { return nil },
	})
	return a
}

func (a *App) FindDuplicates(path string, similarityThreshold int) (*DedupeResult, error) {
	return a.Service.FindDuplicates(context.Background(), path, similarityThreshold)
}

func (a *App) MoveDuplicates(dirPath string, paths []string) (*MoveDuplicatesResult, error) {
	return a.Service.MoveDuplicates(context.Background(), dirPath, paths)
}

func (a *App) UndoDuplicateMove(dirPath string) (*UndoDuplicatesResult, error) {
	return a.Service.UndoDuplicateMove(context.Background(), dirPath)
}

func (a *App) GetSimilarGroups(dirPath string) ([]SimilarGroup, error) {
	return a.SimilarGroups(context.Background(), dirPath)
}

func (a *App) SetSimilarKeep(dirPath, photoPath string, keep bool) error {
	return a.Service.SetSimilarKeep(context.Background(), dirPath, photoPath, keep)
}

func (a *App) PlanRejects(dirPath string, withPartners bool, leave []string) (*RejectPlan, error) {
	return a.Service.PlanRejects(context.Background(), dirPath, withPartners, leave)
}

func (a *App) MoveRejects(dirPath, planID string) (*MoveRejectsResult, error) {
	return a.Service.MoveRejects(context.Background(), dirPath, planID)
}

func (a *App) UndoRejectMove(dirPath string) (*UndoDuplicatesResult, error) {
	return a.Service.UndoRejectMove(context.Background(), dirPath)
}

func (a *App) GetRejectUndoCount(dirPath string) (int, error) {
	return a.RejectUndoCount(dirPath)
}

func (a *App) GetRejected(dirPath string) ([]string, error) {
	return a.store.GetRejectedInDirectory(dirPath)
}

func (a *App) SetPhotoFlags(paths []string, sessionID, flag string) error {
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	return a.store.SetFlags(by, paths, sessionID, storage.Flag(flag))
}

func (a *App) SetPhotoRating(path string, rating int) error {
	return a.SetPhotoRatings([]string{path}, rating)
}

func (a *App) SetPhotoRatings(paths []string, rating int) error {
	asked := a.ratings.AskedAbout(paths)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.SaveRatings(by, paths, rating); err != nil {
		return err
	}
	a.ratings.RatedByHand(paths, asked)
	return nil
}

func (a *App) GetRatingsForDirectory(dirPath string) (map[string]int, error) {
	return a.store.GetRatingsInDirectory(dirPath)
}

func (a *App) GetSelections(sessionID string) (map[string]bool, error) {
	return a.store.GetSelections(sessionID)
}

func (a *App) GetJobs() []jobs.Job { return a.jobs.Jobs() }

func newTestStore(t *testing.T) (*storage.SQLiteStore, error) {
	t.Helper()
	return storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
}

// actor is who the tests' own writes are by.
func actor(store interface{ Person() (trace.By, error) }) trace.By {
	by, err := store.Person()
	if err != nil {
		panic(err)
	}
	return by
}

func (a *App) CheckDedupStatus(dirPath string) (*DedupStatus, error) {
	return a.Status(dirPath)
}

const (
	jobRejects     = JobRejects
	jobRejectsUndo = JobRejectsUndo
)

func TestMain(m *testing.M) {
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	os.Exit(m.Run())
}
