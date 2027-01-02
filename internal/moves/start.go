package moves

import (
	"context"
	"cullsnap/internal/safely"
	"errors"
	"path/filepath"
)

// ErrChosen ends a prepared search whose result would undo a choice that the
// person made.
var ErrChosen = errors.New("you chose which shots stay while the search ran, so its result was not kept")

type keepChoicesKey struct{}

// saveSearch stores the groups that a search found. Where the search was not
// started by the person, a choice made in the meantime stays.
func (s *Service) saveSearch(ctx context.Context, dir string, groups []DuplicateGroup) error {
	if keep, _ := ctx.Value(keepChoicesKey{}).(bool); keep {
		// Under the lock of the choices, so that none is made between the look
		// and the replacing.
		s.similarKeepMu.Lock()
		defer s.similarKeepMu.Unlock()
		chosen, err := s.KeepChosen(ctx, dir)
		if err != nil {
			return err
		}
		if chosen {
			return ErrChosen
		}
	}
	return s.saveSimilarGroups(dir, groups)
}

// PrepareSearch is FindDuplicates in two steps, for a caller that is not the
// person and must know at once whether the search can start: it takes the
// search's turn, and run, which has to be called, searches and gives the turn
// back. stop ends the search. It is not noted as a folder the person opened, and
// its result is dropped if the person has chosen shots by then.
func (s *Service) PrepareSearch(parent context.Context, path string, similarityThreshold int) (run func() error, stop context.CancelFunc, err error) {
	own, stop := context.WithCancel(context.WithValue(parent, keepChoicesKey{}, true))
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
