package moves

import (
	"context"
	"cullsnap/internal/safely"
	"path/filepath"
)

// PrepareSearch is FindDuplicates in two steps, for a caller that must know at
// once whether the search can start: it takes the search's turn, and run, which
// has to be called, searches and gives the turn back. stop ends the search.
func (s *Service) PrepareSearch(parent context.Context, path string, similarityThreshold int) (run func() error, stop context.CancelFunc, err error) {
	own, stop := context.WithCancel(parent)
	ctx, finish, err := s.locks.StartRun(own)
	if err != nil {
		stop()
		return nil, nil, err
	}
	return func() (err error) {
		defer stop()
		defer finish()
		ctx, progress, job := s.listedJob(ctx, JobDuplicates, path, "dedupe-progress")
		defer job.Finish(ctx, &err)
		return safely.Do("similar search", func() error {
			_, err := s.findDuplicates(ctx, path, similarityThreshold, progress)
			return err
		})
	}, stop, nil
}

// KeepChosen reports whether the person has chosen which shots of a group of
// the last search of dirPath stay, which a new search would forget.
func (s *Service) KeepChosen(ctx context.Context, dirPath string) (bool, error) {
	groups, err := s.similarGroups(ctx, filepath.Clean(dirPath))
	if err != nil {
		return false, err
	}
	for i := range groups {
		if groups[i].chosen {
			return true, nil
		}
	}
	return false, nil
}
