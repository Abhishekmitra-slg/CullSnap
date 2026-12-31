package app

import (
	"context"
	"sync"
)

// fileLock is the lock on the files of shots. Unlike a mutex its wait can be given
// up, so that Stop works while something else holds it. The zero value is ready.
type fileLock struct {
	once sync.Once
	slot chan struct{}
}

func (l *fileLock) held() chan struct{} {
	l.once.Do(func() { l.slot = make(chan struct{}, 1) })
	return l.slot
}

// Lock waits for the lock.
func (l *fileLock) Lock() { l.held() <- struct{}{} }

// LockContext waits for the lock until ctx ends. It holds it only if it returns nil.
func (l *fileLock) LockContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case l.held() <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TryLock takes the lock if it is free.
func (l *fileLock) TryLock() bool {
	select {
	case l.held() <- struct{}{}:
		return true
	default:
		return false
	}
}

// Unlock releases the lock.
func (l *fileLock) Unlock() { <-l.held() }
