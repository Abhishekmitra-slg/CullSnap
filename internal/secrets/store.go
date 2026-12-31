package secrets

import (
	"context"
	"cullsnap/internal/logger"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

// keychainWait is how long a caller waits for the keychain. A locked keychain
// waits for the person, and go-keyring takes no context.
const keychainWait = 60 * time.Second

var (
	// ErrNotFound means that there is no key for the id.
	ErrNotFound = errors.New("secrets: no key is saved")
	// ErrUnavailable means that the keychain did not do what was asked: there is
	// none, it refused, or it did not answer in time.
	ErrUnavailable = errors.New("secrets: the keychain is not available")
)

// Store keeps keys by provider id.
type Store interface {
	// Get returns the key of id, or ErrNotFound or ErrUnavailable.
	Get(ctx context.Context, id string) (Key, error)
	// Set saves the key of id in place of any earlier one. After an error the key is
	// not saved, also if the keychain gets to it later.
	Set(ctx context.Context, id string, key Key, keep Keep) error
	// Delete removes the key of id. It is no error if there is none. The copy in
	// memory is gone even if Delete fails.
	Delete(ctx context.Context, id string) error
}

// Keep says for how long a key is kept.
type Keep int

const (
	// InKeychain saves the key in the system's keychain.
	InKeychain Keep = iota
	// UntilQuit holds the key in memory only. It leaves the keychain alone, so a
	// key saved there earlier is found again after a restart.
	UntilQuit
)

// NewStore returns the store that uses the system's keychain.
func NewStore() Store { return newStore(systemKeychain{}, time.After) }

// source says where the copy of a key in memory came from.
type source int

const (
	noCopy       source = iota
	keychainCopy        // the keychain holds it too
	sessionCopy         // UntilQuit: memory is the only place
)

// entry is the state of one id. store.mu guards it.
type entry struct {
	// generation is raised by each Set and Delete. A keychain call that started
	// under an earlier one must not put its key into memory.
	generation uint64
	held       Key
	source     source
	// last is closed when the newest keychain call for the id has ended.
	last <-chan struct{}
}

func (e *entry) hold(key Key, from source) { e.held, e.source = key, from }

func (e *entry) forget() { e.hold(Key{}, noCopy) }

func (e *entry) forgetKeychainCopy() {
	if e.source == keychainCopy {
		e.forget()
	}
}

// call is one caller's wait for the keychain. store.mu guards abandoned and
// answered, of which at most one becomes true.
type call struct {
	abandoned bool // the caller was told that it failed
	answered  bool // the result is on its way to the caller
	result    chan result
}

type result struct {
	key Key
	err error
}

type store struct {
	keychain keychain
	after    func(time.Duration) <-chan time.Time

	mu      sync.Mutex
	entries map[string]*entry
}

func newStore(kc keychain, after func(time.Duration) <-chan time.Time) *store {
	return &store{keychain: kc, after: after, entries: map[string]*entry{}}
}

// entryLocked returns the state of id. s.mu must be held.
func (s *store) entryLocked(id string) *entry {
	e := s.entries[id]
	if e == nil {
		e = &entry{}
		s.entries[id] = e
	}
	return e
}

func check(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("secrets: no id")
	}
	return ctx.Err()
}

func (s *store) Get(ctx context.Context, id string) (Key, error) {
	if err := check(ctx, id); err != nil {
		return Key{}, err
	}

	s.mu.Lock()
	e := s.entryLocked(id)
	if e.source != noCopy {
		key := e.held
		s.mu.Unlock()
		logDebug("secrets: key taken from memory", "id", id)
		return key, nil
	}
	generation := e.generation
	c := s.startLocked(e, id, "get", func(c *call) { s.read(c, e, id, generation) })
	s.mu.Unlock()

	r := s.wait(ctx, c, id, "get")
	return r.key, r.err
}

func (s *store) read(c *call, e *entry, id string, generation uint64) {
	s.mu.Lock()
	abandoned, held, from := c.abandoned, e.held, e.source
	s.mu.Unlock()
	if abandoned {
		return
	}
	// A call that was ahead of this one has fetched the key already.
	if from != noCopy {
		s.answer(c, result{key: held})
		return
	}

	value, err := s.keychain.Get(id)
	if errors.Is(err, keyring.ErrNotFound) {
		logDebug("secrets: no key in the keychain", "id", id)
		s.answer(c, result{err: ErrNotFound})
		return
	}
	if err != nil {
		cause := describe(err, "")
		logDebug("secrets: could not read from the keychain", "id", id, "error", cause)
		s.answer(c, result{err: fmt.Errorf("%w: %s", ErrUnavailable, cause)})
		return
	}
	key, err := NewKey(value)
	if err != nil {
		logWarn("secrets: the keychain entry holds no usable key", "id", id)
		s.answer(c, result{err: fmt.Errorf("%w: the saved entry is damaged", ErrNotFound)})
		return
	}

	// Kept also if the caller has stopped waiting: the next one need not ask again.
	s.mu.Lock()
	if e.generation == generation {
		e.hold(key, keychainCopy)
	}
	s.mu.Unlock()
	logDebug("secrets: key read from the keychain", "id", id)
	s.answer(c, result{key: key})
}

func (s *store) Set(ctx context.Context, id string, key Key, keep Keep) error {
	if err := check(ctx, id); err != nil {
		return err
	}
	if key.IsZero() {
		return ErrInvalidKey
	}
	if keep != InKeychain && keep != UntilQuit {
		return fmt.Errorf("secrets: unknown way to keep a key: %d", keep)
	}

	s.mu.Lock()
	e := s.entryLocked(id)
	e.generation++
	if keep == UntilQuit {
		e.hold(key, sessionCopy)
		s.mu.Unlock()
		logDebug("secrets: key held until CullSnap closes", "id", id)
		return nil
	}
	generation := e.generation
	c := s.startLocked(e, id, "set", func(c *call) { s.write(c, e, id, key, generation) })
	s.mu.Unlock()

	return s.wait(ctx, c, id, "set").err
}

func (s *store) write(c *call, e *entry, id string, key Key, generation uint64) {
	s.mu.Lock()
	abandoned := c.abandoned
	s.mu.Unlock()
	if abandoned {
		logDebug("secrets: not saving a key whose caller gave up", "id", id)
		return
	}

	err := s.keychain.Set(id, key.Reveal())
	if err == nil {
		err = s.verify(e, id, key)
	}
	if err != nil {
		cause := describe(err, key.Reveal())
		logDebug("secrets: could not save to the keychain", "id", id, "error", cause)
		s.answer(c, result{err: fmt.Errorf("%w: %s", ErrUnavailable, cause)})
		return
	}

	s.mu.Lock()
	// The keychain has changed, so an earlier copy of it is out of date.
	e.forgetKeychainCopy()
	abandoned = c.abandoned
	if !abandoned {
		c.answered = true
		if e.generation == generation {
			e.hold(key, keychainCopy)
		}
	}
	s.mu.Unlock()

	if !abandoned {
		logDebug("secrets: key saved to the keychain", "id", id)
		c.result <- result{}
		return
	}

	// The caller was told that the key is not saved, so take it out again. This
	// cannot remove a newer key: calls for one id run one at a time, and a newer
	// Set has not written yet.
	if err := s.keychain.Delete(id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		logWarn("secrets: could not undo a late save", "id", id, "error", describe(err, key.Reveal()))
		return
	}
	logDebug("secrets: undid a late save", "id", id)
}

// verify reads back what was just saved. On a Mac, go-keyring learns only the
// exit code of `security -i`, which can be 0 although nothing was added, so a
// successful Set alone is no proof that the key will be there after a restart.
func (s *store) verify(e *entry, id string, key Key) error {
	saved, err := s.keychain.Get(id)
	if err == nil && saved == key.Reveal() {
		return nil
	}

	s.mu.Lock()
	// The keychain may have changed, so an earlier copy of it can't be trusted.
	e.forgetKeychainCopy()
	s.mu.Unlock()

	switch {
	case err == nil, errors.Is(err, keyring.ErrNotFound):
		// Nothing, or another value, is there. What is there is left alone.
		return errors.New("the keychain did not keep the key")
	default:
		// The key may be there. The caller is told that it is not, so take it out.
		if delErr := s.keychain.Delete(id); delErr != nil && !errors.Is(delErr, keyring.ErrNotFound) {
			logWarn("secrets: could not remove a key that can't be read back", "id", id,
				"error", describe(delErr, key.Reveal()))
		}
		return fmt.Errorf("the saved key could not be read back: %s", describe(err, key.Reveal()))
	}
}

func (s *store) Delete(ctx context.Context, id string) error {
	if err := check(ctx, id); err != nil {
		return err
	}

	s.mu.Lock()
	e := s.entryLocked(id)
	e.generation++
	e.forget()
	c := s.startLocked(e, id, "delete", func(c *call) { s.remove(c, e, id) })
	s.mu.Unlock()

	return s.wait(ctx, c, id, "delete").err
}

// remove runs also if the caller has stopped waiting: the person asked for the key
// to go.
func (s *store) remove(c *call, e *entry, id string) {
	err := s.keychain.Delete(id)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		cause := describe(err, "")
		logDebug("secrets: could not delete from the keychain", "id", id, "error", cause)
		s.answer(c, result{err: fmt.Errorf("%w: %s", ErrUnavailable, cause)})
		return
	}
	s.mu.Lock()
	e.forgetKeychainCopy()
	s.mu.Unlock()
	logDebug("secrets: key deleted", "id", id)
	s.answer(c, result{})
}

// startLocked runs fn in its own goroutine, after every earlier keychain call for
// the same id has ended. That order is what keeps a late call from overwriting or
// removing what a newer one wrote. s.mu must be held.
func (s *store) startLocked(e *entry, id, what string, fn func(*call)) *call {
	c := &call{result: make(chan result, 1)}
	before, done := e.last, make(chan struct{})
	e.last = done
	go func() {
		defer close(done)
		defer func() {
			// The value of a panic is not logged: it could hold the key.
			if rec := recover(); rec != nil {
				logWarn("secrets: the keychain call panicked", "id", id, "call", what, "type", fmt.Sprintf("%T", rec))
				s.answer(c, result{err: ErrUnavailable})
			}
		}()
		if before != nil {
			<-before
		}
		fn(c)
	}()
	return c
}

// answer gives r to the caller, if it is still waiting and has no answer yet.
func (s *store) answer(c *call, r result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.abandoned || c.answered {
		return
	}
	c.answered = true
	c.result <- r // buffered, and only sent once
}

// wait returns the answer to c, or gives up after keychainWait or when ctx ends.
func (s *store) wait(ctx context.Context, c *call, id, what string) result {
	var gaveUp error
	select {
	case r := <-c.result:
		return r
	case <-s.after(keychainWait):
		gaveUp = fmt.Errorf("%w: no answer in %s", ErrUnavailable, keychainWait)
	case <-ctx.Done():
		gaveUp = ctx.Err()
	}

	s.mu.Lock()
	answered := c.answered
	if !answered {
		c.abandoned = true
	}
	s.mu.Unlock()
	// The answer came in the same moment: it stands, as the work is done.
	if answered {
		return <-c.result
	}
	logDebug("secrets: stopped waiting for the keychain", "id", id, "call", what, "error", gaveUp)
	return result{err: gaveUp}
}

// describe words a keychain error for the log and for callers, without any part of
// a key.
func describe(err error, value string) string {
	// This error quotes a byte of the stored value.
	var damaged hex.InvalidByteError
	if errors.As(err, &damaged) {
		return "the saved entry is damaged"
	}
	if value == "" {
		return err.Error()
	}
	return strings.ReplaceAll(err.Error(), value, redacted)
}

func logDebug(msg string, args ...any) {
	if logger.Log != nil {
		logger.Log.Debug(msg, args...)
	}
}

func logWarn(msg string, args ...any) {
	if logger.Log != nil {
		logger.Log.Warn(msg, args...)
	}
}
