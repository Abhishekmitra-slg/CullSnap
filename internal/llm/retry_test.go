package llm_test

import (
	"context"
	"cullsnap/internal/llm"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skipClock passes every wait at once.
type skipClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func (c *skipClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *skipClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	c.waits = append(c.waits, d)
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

func (c *skipClock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func gate(workers int) (*llm.Gate, *skipClock) {
	clock := &skipClock{now: time.Unix(1000, 0)}
	g := llm.NewGateWithClock(workers, clock)
	llm.SetRandom(g, func() float64 { return 0 })
	return g, clock
}

// one sends one request of a try that ends with err.
func one(t *testing.T, try *llm.Try, err error) (bool, error) {
	t.Helper()
	require.NoError(t, try.Enter(context.Background()))
	return try.Done(err)
}

func failed(kind llm.Kind) *llm.Error { return &llm.Error{Kind: kind} }

func reason(t *testing.T, stop error) llm.StopReason {
	t.Helper()
	var s *llm.StopError
	require.ErrorAs(t, stop, &s)
	return s.Reason
}

func TestGateStopsAtOnce(t *testing.T) {
	for kind, want := range map[llm.Kind]llm.StopReason{
		llm.Auth: llm.StopAuth, llm.NoCredit: llm.StopNoCredit, llm.NoModel: llm.StopNoModel, llm.Redirect: llm.StopRedirect,
	} {
		g, _ := gate(4)
		retry, stop := one(t, g.Try(), failed(kind))
		assert.False(t, retry)
		assert.Equal(t, want, reason(t, stop))
		var cause *llm.Error
		assert.ErrorAs(t, stop, &cause)
		assert.Equal(t, want, reason(t, g.Try().Enter(context.Background())), "no one else sends")
	}

	g, _ := gate(1)
	_, stop := one(t, g.Try(), &llm.Error{Kind: llm.Unavailable, RetryAfter: 40 * time.Minute})
	var s *llm.StopError
	require.ErrorAs(t, stop, &s)
	assert.Equal(t, llm.StopLongWait, s.Reason)
	assert.Equal(t, 40*time.Minute, s.Wait)
}

func TestGatePhotoFails(t *testing.T) {
	g, _ := gate(1)
	for _, err := range []error{failed(llm.BadAnswer), failed(llm.TooLarge), errors.New("other"), context.Canceled} {
		retry, stop := one(t, g.Try(), err)
		assert.False(t, retry)
		assert.NoError(t, stop)
	}
}

func TestGateTriesAndGivesUp(t *testing.T) {
	g, clock := gate(1)
	for photo := range 3 {
		try := g.Try()
		for n := range 3 {
			retry, stop := one(t, try, failed(llm.Unreachable))
			require.True(t, retry, "photo %d try %d", photo, n)
			require.NoError(t, stop)
		}
		retry, stop := one(t, try, failed(llm.Unavailable))
		assert.False(t, retry)
		if photo < 2 {
			require.NoError(t, stop)
		} else {
			assert.Equal(t, llm.StopGivingUp, reason(t, stop))
		}
	}
	assert.Equal(t, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}, clock.waits[:3])
}

func TestGateNotAccepting(t *testing.T) {
	g, clock := gate(1)
	try := g.Try()
	// A free key at its daily limit: short waits for ever.
	for range 1000 {
		if err := try.Enter(context.Background()); err != nil {
			assert.Equal(t, llm.StopNotAccepting, reason(t, err))
			break
		}
		retry, stop := try.Done(&llm.Error{Kind: llm.RateLimit, RetryAfter: time.Second})
		if stop != nil {
			assert.Equal(t, llm.StopNotAccepting, reason(t, stop))
			break
		}
		require.True(t, retry)
	}
	assert.InDelta(t, float64(10*time.Minute), float64(clock.now.Sub(time.Unix(1000, 0))), float64(2*time.Second))

	// Also when the last wait would reach far past the limit.
	g, clock = gate(1)
	try = g.Try()
	one(t, try, &llm.Error{Kind: llm.RateLimit, RetryAfter: time.Second})
	clock.pass(9 * time.Minute)
	retry, stop := one(t, try, &llm.Error{Kind: llm.RateLimit, RetryAfter: 4 * time.Minute})
	require.True(t, retry)
	require.NoError(t, stop)
	assert.Equal(t, llm.StopNotAccepting, reason(t, try.Enter(context.Background())))
	assert.Equal(t, 10*time.Minute, clock.now.Sub(time.Unix(1000, 0)))
}

func TestGateSuccessStartsAgain(t *testing.T) {
	g, clock := gate(1)
	for range 5 {
		for _, kind := range []llm.Kind{llm.Unknown, llm.Unknown, llm.BadRequest, llm.BadRequest} {
			retry, stop := one(t, g.Try(), failed(kind))
			assert.False(t, retry)
			require.NoError(t, stop)
		}
		clock.pass(9 * time.Minute)
		_, stop := one(t, g.Try(), nil)
		require.NoError(t, stop)
	}
}

func TestGateInARow(t *testing.T) {
	for kind, want := range map[llm.Kind]llm.StopReason{llm.Unknown: llm.StopNoAnswer, llm.BadRequest: llm.StopRefused} {
		g, _ := gate(4)
		for range 2 {
			_, stop := one(t, g.Try(), failed(kind))
			require.NoError(t, stop)
			// Another kind of failure does not start the count again.
			_, stop = one(t, g.Try(), failed(llm.BadAnswer))
			require.NoError(t, stop)
		}
		_, stop := one(t, g.Try(), failed(kind))
		assert.Equal(t, want, reason(t, stop))
	}
	for _, param := range []string{"reasoning_effort", "max_tokens", "max_completion_tokens", "response_format"} {
		g, _ := gate(4)
		_, stop := one(t, g.Try(), &llm.Error{Kind: llm.BadRequest, Param: param})
		assert.Equal(t, llm.StopRefused, reason(t, stop), param)
	}
}

func TestGateBackoff(t *testing.T) {
	g, clock := gate(1)
	try := g.Try()
	for range 7 {
		one(t, try, failed(llm.RateLimit))
	}
	require.NoError(t, try.Enter(context.Background()))
	s := time.Second
	assert.Equal(t, []time.Duration{2 * s, 4 * s, 8 * s, 16 * s, 32 * s, 60 * s, 60 * s}, clock.waits)

	g, clock = gate(1)
	llm.SetRandom(g, func() float64 { return 1 })
	try = g.Try()
	one(t, try, &llm.Error{Kind: llm.RateLimit, RetryAfter: 8 * s})
	require.NoError(t, try.Enter(context.Background()))
	assert.Equal(t, []time.Duration{10 * s}, clock.waits, "up to a quarter more")
}

func TestGateHalvesWorkers(t *testing.T) {
	g := llm.NewGate(4)
	ctx := context.Background()
	tries := []*llm.Try{g.Try(), g.Try(), g.Try(), g.Try()}
	for _, try := range tries {
		require.NoError(t, try.Enter(ctx))
	}
	for _, try := range tries[:3] {
		retry, stop := try.Done(&llm.Error{Kind: llm.RateLimit, RetryAfter: time.Millisecond})
		require.True(t, retry)
		require.NoError(t, stop)
	}
	time.Sleep(5 * time.Millisecond)
	// One request is still out and two may be: one more gets in, not two.
	require.NoError(t, tries[0].Enter(ctx))
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	assert.ErrorIs(t, tries[1].Enter(short), context.DeadlineExceeded)

	entered := make(chan error)
	go func() { entered <- tries[1].Enter(ctx) }()
	tries[0].Leave()
	tries[0].Leave() // a second time does nothing
	require.NoError(t, <-entered)
}

// Every wait ends at once when the job is stopped or the run stops.
func TestGateWaitsEnd(t *testing.T) {
	g := llm.NewGate(2)
	try := g.Try()
	require.NoError(t, try.Enter(context.Background()))
	try.Done(&llm.Error{Kind: llm.RateLimit, RetryAfter: time.Minute})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- try.Enter(ctx) }()
	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting after the job was stopped")
	}

	g = llm.NewGate(2)
	first, second := g.Try(), g.Try()
	require.NoError(t, first.Enter(context.Background()))
	require.NoError(t, second.Enter(context.Background()))
	first.Done(&llm.Error{Kind: llm.RateLimit, RetryAfter: time.Minute})
	go func() { done <- first.Enter(context.Background()) }()
	time.Sleep(10 * time.Millisecond)
	second.Done(failed(llm.Auth))
	select {
	case err := <-done:
		assert.Equal(t, llm.StopAuth, reason(t, err))
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting after the run stopped")
	}
}

func TestGateParallel(t *testing.T) {
	g := llm.NewGate(4)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			try := g.Try()
			for range 50 {
				if try.Enter(context.Background()) != nil {
					return
				}
				var err error
				if i%4 == 0 {
					err = failed(llm.BadAnswer)
				}
				try.Done(err)
			}
		})
	}
	wg.Wait()
}
