package secrets

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

const (
	oldValue = "sk-OLDOLDOLDOLD-JJQQ"
	newValue = "sk-NEWNEWNEWNEW-VVKK"
)

// fakeKeychain is a keychain in memory. A test can make its calls wait, as a
// locked keychain does, or fail.
type fakeKeychain struct {
	mu      sync.Mutex
	values  map[string]string
	calls   []string
	errs    map[string]error         // by operation
	gates   map[string]chan struct{} // by operation
	started chan string              // gets the operation of every call
	panics  bool
	drops   bool // Set reports success and stores nothing
}

func newFake() *fakeKeychain {
	return &fakeKeychain{
		values:  map[string]string{},
		errs:    map[string]error{},
		gates:   map[string]chan struct{}{},
		started: make(chan string, 100),
	}
}

// enter records a call, waits at its gate and returns with f.mu held.
func (f *fakeKeychain) enter(op, id string) error {
	f.mu.Lock()
	f.calls = append(f.calls, op+" "+id)
	gate, panics := f.gates[op], f.panics
	f.mu.Unlock()
	f.started <- op
	if panics {
		panic("keychain broke")
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	return f.errs[op]
}

func (f *fakeKeychain) Get(id string) (string, error) {
	err := f.enter("get", id)
	defer f.mu.Unlock()
	if err != nil {
		return "", err
	}
	v, ok := f.values[id]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (f *fakeKeychain) Set(id, value string) error {
	err := f.enter("set", id)
	defer f.mu.Unlock()
	if err == nil && !f.drops {
		f.values[id] = value
	}
	return err
}

func (f *fakeKeychain) Delete(id string) error {
	err := f.enter("delete", id)
	defer f.mu.Unlock()
	if err != nil {
		return err
	}
	if _, ok := f.values[id]; !ok {
		return keyring.ErrNotFound
	}
	delete(f.values, id)
	return nil
}

// hold makes the calls of op wait until the returned function is called.
func (f *fakeKeychain) hold(op string) (release func()) {
	gate := make(chan struct{})
	f.mu.Lock()
	f.gates[op] = gate
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.gates, op)
		f.mu.Unlock()
		close(gate)
	}
}

func (f *fakeKeychain) fail(op string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[op] = err
}

func (f *fakeKeychain) value(id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[id]
	return v, ok
}

func (f *fakeKeychain) put(id, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[id] = value
}

func (f *fakeKeychain) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// fakeClock hands every wait's timer to the test. No timer fires by itself.
type fakeClock struct {
	timers chan chan time.Time
	mu     sync.Mutex
	asked  []time.Duration
}

func (c *fakeClock) after(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.asked = append(c.asked, d)
	c.mu.Unlock()
	c.timers <- ch
	return ch
}

// next returns the timer of the next caller that waits.
func (c *fakeClock) next(t *testing.T) chan time.Time {
	t.Helper()
	return receive(t, c.timers)
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		require.FailNow(t, "nothing arrived")
		panic("unreachable")
	}
}

func testStore() (*store, *fakeKeychain, *fakeClock) {
	f := newFake()
	c := &fakeClock{timers: make(chan chan time.Time, 100)}
	return newStore(f, c.after), f, c
}

// settle waits until every keychain call for id has ended.
func settle(t *testing.T, s *store, id string) {
	t.Helper()
	s.mu.Lock()
	last := s.entryLocked(id).last
	s.mu.Unlock()
	if last != nil {
		receive(t, last)
	}
}

func goSet(ctx context.Context, s *store, key Key) <-chan error {
	out := make(chan error, 1)
	go func() { out <- s.Set(ctx, "p", key, InKeychain) }()
	return out
}

func get(t *testing.T, s *store) string {
	t.Helper()
	key, err := s.Get(context.Background(), "p")
	require.NoError(t, err)
	return key.Reveal()
}

func TestSetGetDelete(t *testing.T) {
	ctx := context.Background()
	s, f, _ := testStore()

	_, err := s.Get(ctx, "p")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, s.Set(ctx, "p", mustKey(t, oldValue), InKeychain))
	v, _ := f.value("p")
	assert.Equal(t, oldValue, v)
	assert.Equal(t, oldValue, get(t, s))

	require.NoError(t, s.Delete(ctx, "p"))
	_, ok := f.value("p")
	assert.False(t, ok)
	_, err = s.Get(ctx, "p")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, s.Delete(ctx, "p"), "no error if absent")
}

func TestKeychainIsAskedOnce(t *testing.T) {
	s, f, _ := testStore()
	f.put("p", oldValue)
	release := f.hold("get")

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			key, err := s.Get(context.Background(), "p")
			assert.NoError(t, err)
			assert.Equal(t, oldValue, key.Reveal())
		})
	}
	receive(t, f.started)
	release()
	wg.Wait()
	assert.Equal(t, oldValue, get(t, s))
	assert.Equal(t, []string{"get p"}, f.log())
}

func TestDeleteEmptiesTheCopyInMemory(t *testing.T) {
	tests := []struct {
		name      string
		keep      Keep
		deleteErr error
	}{
		{"keychain copy", InKeychain, nil},
		{"session copy", UntilQuit, nil},
		{"keychain copy, delete fails", InKeychain, errors.New("locked")},
		{"session copy, no keychain", UntilQuit, keyring.ErrUnsupportedPlatform},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			s, f, _ := testStore()
			require.NoError(t, s.Set(ctx, "p", mustKey(t, oldValue), tt.keep))
			f.fail("delete", tt.deleteErr)
			err := s.Delete(ctx, "p")
			if tt.deleteErr != nil {
				require.ErrorIs(t, err, ErrUnavailable)
			} else {
				require.NoError(t, err)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			assert.True(t, s.entries["p"].held.IsZero())
			assert.Equal(t, noCopy, s.entries["p"].source)
		})
	}
}

// A changed base URL goes through Delete, so the new key must be read afresh.
func TestDeleteThenSetAsksForTheNewKey(t *testing.T) {
	ctx := context.Background()
	s, f, _ := testStore()
	require.NoError(t, s.Set(ctx, "p", mustKey(t, oldValue), InKeychain))
	require.NoError(t, s.Delete(ctx, "p"))
	f.put("p", newValue)
	assert.Equal(t, newValue, get(t, s))
}

func TestUntilQuit(t *testing.T) {
	ctx := context.Background()
	s, f, _ := testStore()
	require.NoError(t, s.Set(ctx, "p", mustKey(t, oldValue), UntilQuit))
	assert.Equal(t, oldValue, get(t, s))
	assert.Empty(t, f.log(), "the keychain is not touched")

	other, _, _ := testStore()
	_, err := other.Get(ctx, "p")
	require.ErrorIs(t, err, ErrNotFound, "gone with the process")
}

func TestBadArguments(t *testing.T) {
	done, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := context.Background()
	key := mustKey(t, oldValue)
	tests := []struct {
		name string
		call func(s *store) error
		want error
	}{
		{"get without id", func(s *store) error { _, err := s.Get(ctx, ""); return err }, nil},
		{"set without id", func(s *store) error { return s.Set(ctx, "", key, InKeychain) }, nil},
		{"delete without id", func(s *store) error { return s.Delete(ctx, "") }, nil},
		{"zero key", func(s *store) error { return s.Set(ctx, "p", Key{}, InKeychain) }, ErrInvalidKey},
		{"unknown keep", func(s *store) error { return s.Set(ctx, "p", key, Keep(7)) }, nil},
		{"get cancelled", func(s *store) error { _, err := s.Get(done, "p"); return err }, context.Canceled},
		{"set cancelled", func(s *store) error { return s.Set(done, "p", key, InKeychain) }, context.Canceled},
		{"delete cancelled", func(s *store) error { return s.Delete(done, "p") }, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, f, _ := testStore()
			err := tt.call(s)
			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			assert.Empty(t, f.log())
		})
	}
}

func TestKeychainErrors(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name, op string
		err      error
		call     func(t *testing.T, s *store) error
	}{
		{"get", "get", errors.New("no secret service"), func(_ *testing.T, s *store) error { _, err := s.Get(ctx, "p"); return err }},
		{"get of a damaged entry", "get", hex.InvalidByteError('Q'), func(_ *testing.T, s *store) error { _, err := s.Get(ctx, "p"); return err }},
		{"set", "set", errors.New("refused " + newValue), func(t *testing.T, s *store) error { return s.Set(ctx, "p", mustKey(t, newValue), InKeychain) }},
		{"delete", "delete", keyring.ErrUnsupportedPlatform, func(_ *testing.T, s *store) error { return s.Delete(ctx, "p") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, f, _ := testStore()
			f.fail(tt.op, tt.err)
			err := tt.call(t, s)
			require.ErrorIs(t, err, ErrUnavailable)
			assert.NotContains(t, err.Error(), "NEWNEW")
			assert.NotContains(t, err.Error(), "'Q'")
		})
	}
}

func TestDamagedEntry(t *testing.T) {
	s, f, _ := testStore()
	f.put("p", "not a key")
	_, err := s.Get(context.Background(), "p")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestPanicIsAnError(t *testing.T) {
	s, f, _ := testStore()
	f.panics = true
	_, err := s.Get(context.Background(), "p")
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestGivesUpAfterSixtySeconds(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name, op string
		call     func(t *testing.T, s *store) error
	}{
		{"get", "get", func(_ *testing.T, s *store) error { _, err := s.Get(ctx, "p"); return err }},
		{"set", "set", func(t *testing.T, s *store) error { return s.Set(ctx, "p", mustKey(t, newValue), InKeychain) }},
		{"delete", "delete", func(_ *testing.T, s *store) error { return s.Delete(ctx, "p") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, f, clock := testStore()
			release := f.hold(tt.op)
			errs := make(chan error, 1)
			go func() { errs <- tt.call(t, s) }()
			timer := clock.next(t)
			receive(t, f.started)
			timer <- time.Now()
			require.ErrorIs(t, receive(t, errs), ErrUnavailable)
			assert.Equal(t, []time.Duration{60 * time.Second}, clock.asked)
			release()
			settle(t, s, "p")
		})
	}
}

// A Set that ends after its caller was told it failed is undone.
func TestLateSetIsUndone(t *testing.T) {
	tests := []struct {
		name string
		stop func(timer chan time.Time, cancel context.CancelFunc)
		want error
	}{
		{"timed out", func(timer chan time.Time, _ context.CancelFunc) { timer <- time.Now() }, ErrUnavailable},
		{"cancelled", func(_ chan time.Time, cancel context.CancelFunc) { cancel() }, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s, f, clock := testStore()
			release := f.hold("set")
			errs := goSet(ctx, s, mustKey(t, oldValue))
			timer := clock.next(t)
			receive(t, f.started)
			tt.stop(timer, cancel)
			require.ErrorIs(t, receive(t, errs), tt.want)

			release()
			settle(t, s, "p")
			_, ok := f.value("p")
			assert.False(t, ok, "the late key is taken out again")
			assert.Equal(t, []string{"set p", "get p", "delete p"}, f.log())
			_, err := s.Get(context.Background(), "p")
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// The late Set ends before the newer one is made.
func TestLateSetBeforeANewerSet(t *testing.T) {
	ctx := context.Background()
	s, f, clock := testStore()
	release := f.hold("set")
	errs := goSet(ctx, s, mustKey(t, oldValue))
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.ErrorIs(t, receive(t, errs), ErrUnavailable)
	release()
	settle(t, s, "p")

	require.NoError(t, s.Set(ctx, "p", mustKey(t, newValue), InKeychain))
	v, _ := f.value("p")
	assert.Equal(t, newValue, v)
	assert.Equal(t, newValue, get(t, s))
}

// The late Set ends after the newer one was made: the newer key must be neither
// removed nor overwritten.
func TestLateSetAfterANewerSet(t *testing.T) {
	ctx := context.Background()
	s, f, clock := testStore()
	release := f.hold("set")
	first := goSet(ctx, s, mustKey(t, oldValue))
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.ErrorIs(t, receive(t, first), ErrUnavailable)

	second := goSet(ctx, s, mustKey(t, newValue))
	clock.next(t)
	assert.Equal(t, []string{"set p"}, f.log(), "the newer call waits for the older one")
	release()
	require.NoError(t, receive(t, second))
	settle(t, s, "p")

	v, _ := f.value("p")
	assert.Equal(t, newValue, v)
	assert.Equal(t, newValue, get(t, s))
	assert.Equal(t, []string{"set p", "get p", "delete p", "set p", "get p"}, f.log())
}

// A newer Set that is given up while it still waits writes nothing, and the older
// late one is undone all the same.
func TestBothSetsGivenUp(t *testing.T) {
	ctx := context.Background()
	s, f, clock := testStore()
	release := f.hold("set")
	first := goSet(ctx, s, mustKey(t, oldValue))
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.Error(t, receive(t, first))

	second := goSet(ctx, s, mustKey(t, newValue))
	clock.next(t) <- time.Now()
	require.Error(t, receive(t, second))

	release()
	settle(t, s, "p")
	_, ok := f.value("p")
	assert.False(t, ok)
	assert.Equal(t, []string{"set p", "get p", "delete p"}, f.log())
}

// A newer key held until quit survives the undoing of a late Set.
func TestLateSetAfterANewerSessionKey(t *testing.T) {
	ctx := context.Background()
	s, f, clock := testStore()
	release := f.hold("set")
	first := goSet(ctx, s, mustKey(t, oldValue))
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.Error(t, receive(t, first))

	require.NoError(t, s.Set(ctx, "p", mustKey(t, newValue), UntilQuit))
	release()
	settle(t, s, "p")
	assert.Equal(t, newValue, get(t, s))
	_, ok := f.value("p")
	assert.False(t, ok)
}

// A read or a save that ends after Delete was called must not fill memory again.
func TestDeleteOvertakesEarlierCalls(t *testing.T) {
	for _, op := range []string{"get", "set"} {
		t.Run(op, func(t *testing.T) {
			ctx := context.Background()
			s, f, clock := testStore()
			f.put("p", oldValue)
			release := f.hold(op)
			earlier := make(chan error, 1)
			key := mustKey(t, newValue)
			go func() {
				if op == "set" {
					earlier <- s.Set(ctx, "p", key, InKeychain)
					return
				}
				_, err := s.Get(ctx, "p")
				earlier <- err
			}()
			clock.next(t)
			receive(t, f.started)

			deleted := make(chan error, 1)
			go func() { deleted <- s.Delete(ctx, "p") }()
			clock.next(t)
			release()
			require.NoError(t, receive(t, earlier))
			require.NoError(t, receive(t, deleted))
			settle(t, s, "p")

			_, err := s.Get(ctx, "p")
			require.ErrorIs(t, err, ErrNotFound)
		})
	}
}

// A Delete whose caller gave up still happens.
func TestLateDeleteStillDeletes(t *testing.T) {
	s, f, clock := testStore()
	f.put("p", oldValue)
	release := f.hold("delete")
	errs := make(chan error, 1)
	go func() { errs <- s.Delete(context.Background(), "p") }()
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.ErrorIs(t, receive(t, errs), ErrUnavailable)
	release()
	settle(t, s, "p")
	_, ok := f.value("p")
	assert.False(t, ok)
}

// One id that hangs does not hold up another.
func TestIDsAreIndependent(t *testing.T) {
	ctx := context.Background()
	s, f, clock := testStore()
	release := f.hold("set")
	first := goSet(ctx, s, mustKey(t, oldValue))
	clock.next(t)
	receive(t, f.started)

	_, err := s.Get(ctx, "other")
	require.ErrorIs(t, err, ErrNotFound)
	release()
	require.NoError(t, receive(t, first))
}

func TestLogsHoldNoKey(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	previous := logger.Log
	logger.Log = slog.New(slog.NewJSONHandler(lockedWriter{&mu, &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { logger.Log = previous })

	ctx := context.Background()
	s, f, clock := testStore()
	require.NoError(t, s.Set(ctx, "p", mustKey(t, oldValue), InKeychain))
	get(t, s)
	require.NoError(t, s.Delete(ctx, "p"))
	require.NoError(t, s.Set(ctx, "p", mustKey(t, newValue), UntilQuit))
	f.fail("set", fmt.Errorf("cannot store %s", newValue))
	require.Error(t, s.Set(ctx, "p", mustKey(t, newValue), InKeychain))
	f.fail("set", nil)
	for len(clock.timers) > 0 {
		<-clock.timers
	}
	for len(f.started) > 0 {
		<-f.started
	}
	release := f.hold("set")
	f.fail("delete", fmt.Errorf("cannot undo %s", oldValue))
	errs := goSet(ctx, s, mustKey(t, oldValue))
	timer := clock.next(t)
	receive(t, f.started)
	timer <- time.Now()
	require.Error(t, receive(t, errs))
	release()
	settle(t, s, "p")

	mu.Lock()
	defer mu.Unlock()
	out := buf.String()
	assert.Contains(t, out, "could not undo a late save")
	for _, part := range []string{"OLDOLD", "NEWNEW", "JJQQ", "VVKK"} {
		assert.NotContains(t, out, part)
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// On a Mac a failed add can look like success, so Set must read the key back.
func TestSetThatStoresNothingFails(t *testing.T) {
	tests := []struct {
		name    string
		before  string // key already saved, "" for none
		readErr error
		want    string // what the keychain holds afterwards
	}{
		{name: "nothing saved before"},
		{name: "an earlier key stays", before: "sk-earlier-key-0000", want: "sk-earlier-key-0000"},
		{name: "can't be read back", before: "sk-earlier-key-0000", readErr: errors.New("locked")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kc := newFake()
			if tc.before != "" {
				kc.values["p"] = tc.before
			}
			kc.drops = true
			if tc.readErr != nil {
				kc.fail("get", tc.readErr)
			}
			s := newStore(kc, time.After)
			key, err := NewKey("sk-replacement-key-1111")
			require.NoError(t, err)

			err = s.Set(context.Background(), "p", key, InKeychain)

			require.ErrorIs(t, err, ErrUnavailable)
			assert.NotContains(t, err.Error(), key.Reveal())
			got, _ := kc.value("p")
			assert.Equal(t, tc.want, got)
		})
	}
}
