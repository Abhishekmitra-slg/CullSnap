package photofiles

import (
	"context"
	"errors"
	"sync"
)

// ErrRunning means that another scan, move or undo has not finished.
var ErrRunning = errors.New("another duplicate operation is still running")

// Locks are the locks that the services of the backend share. The zero value is
// ready.
type Locks struct {
	// Files is held while the files of shots are read or changed together.
	Files Lock

	run sync.Mutex // held while a scan, move or undo runs

	mu     sync.Mutex
	cancel context.CancelFunc // stops the run; under mu
}

// StartRun makes scans, moves and undos exclusive, since they work on the same
// files, and registers the run so that CancelRun can stop it. The caller must call
// finish.
func (l *Locks) StartRun(parent context.Context) (ctx context.Context, finish func(), err error) {
	if !l.run.TryLock() {
		return nil, nil, ErrRunning
	}
	ctx, cancel := context.WithCancel(parent)
	l.mu.Lock()
	l.cancel = cancel
	l.mu.Unlock()

	return ctx, func() {
		l.mu.Lock()
		l.cancel = nil
		l.mu.Unlock()
		cancel()
		l.run.Unlock()
	}, nil
}

// CancelRun stops the run, if one is going on.
func (l *Locks) CancelRun() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

// TryPause keeps scans, moves and undos from starting, for work that must not
// meet one and that none can stop. It reports false if one is running; otherwise
// the caller must call resume.
func (l *Locks) TryPause() (resume func(), ok bool) {
	if !l.run.TryLock() {
		return nil, false
	}
	return l.run.Unlock, true
}
