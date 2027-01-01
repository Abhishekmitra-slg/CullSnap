// Package photofiles holds the locks on the photos of the open folders. Whatever
// reads, moves or copies the files of shots takes them, so that no two of them
// split a shot between them.
package photofiles

import (
	"context"
	"sync"
)

// Lock is the lock on the files of shots. Unlike a mutex its wait can be given
// up, so that Stop works while something else holds it. The zero value is ready.
type Lock struct {
	once sync.Once
	slot chan struct{}
}

func (l *Lock) held() chan struct{} {
	l.once.Do(func() { l.slot = make(chan struct{}, 1) })
	return l.slot
}

// Lock waits for the lock.
func (l *Lock) Lock() { l.held() <- struct{}{} }

// LockContext waits for the lock until ctx ends. It holds it only if it returns nil.
func (l *Lock) LockContext(ctx context.Context) error {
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
func (l *Lock) TryLock() bool {
	select {
	case l.held() <- struct{}{}:
		return true
	default:
		return false
	}
}

// Unlock releases the lock.
func (l *Lock) Unlock() { <-l.held() }
