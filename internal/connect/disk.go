package connect

import (
	"context"
	"cullsnap/internal/actions"
	"sync"
	"time"
)

const (
	// slowAfter is how long a look at a folder is waited for, and rootWait a
	// look at one of the permitted folders, which a call may do without.
	slowAfter = 60 * time.Second
	rootWait  = 10 * time.Second
	// joinWithin is how old a look may be for another call to wait for it too. A
	// sleeping disk takes several seconds to answer.
	joinWithin = 15 * time.Second
	// hangingLooks is how many looks at named folders a connection may have
	// under way. Each can hold a thread, and Go ends the app at 10,000 of them,
	// while a program can name any number of folders on a dead drive.
	hangingLooks = 4
	slowMessage  = "the drive of this folder does not answer, try again later"
)

// looks are the looks at folders under way. A drive that hangs never answers, so
// only one look at a folder waits on it, and no call waits for ever: otherwise a
// dead drive would take every place a connection has.
type looks struct {
	mu     sync.Mutex
	byDir  map[string]*look
	within time.Duration // slowAfter if 0
	most   int           // looks under way at once; no limit if 0
}

type look struct {
	started time.Time
	done    chan struct{}
	known   string
	ok      bool
}

func (l *looks) at(ctx context.Context, dir string, check func() (string, bool)) (known string, ok bool, err error) {
	slow := actions.Errorf(actions.CodeFolderSlow, slowMessage)
	l.mu.Lock()
	under := l.byDir[dir]
	switch {
	case under == nil && l.most > 0 && len(l.byDir) >= l.most:
		l.mu.Unlock()
		return "", false, slow
	case under == nil:
		under = &look{started: time.Now(), done: make(chan struct{})}
		if l.byDir == nil {
			l.byDir = map[string]*look{}
		}
		l.byDir[dir] = under
		go func() {
			under.known, under.ok = check()
			l.mu.Lock()
			delete(l.byDir, dir)
			l.mu.Unlock()
			close(under.done)
		}()
	case time.Since(under.started) > joinWithin:
		l.mu.Unlock()
		return "", false, slow
	}
	within := l.within
	l.mu.Unlock()
	if within == 0 {
		within = slowAfter
	}
	select {
	case <-under.done:
		return under.known, under.ok, nil
	case <-ctx.Done():
		return "", false, slow
	case <-time.After(within):
		return "", false, slow
	}
}
