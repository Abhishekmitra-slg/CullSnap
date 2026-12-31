package llm

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

const (
	firstWait   = 2 * time.Second
	longestWait = time.Minute
	jitterShare = 0.25
	// A longer Retry-After stops the run.
	maxAskedWait = 5 * time.Minute
	// This long without one successful request stops the run.
	noSuccessLimit = 10 * time.Minute
	rateWindow     = time.Minute
	ratesToHalve   = 3
	triesPerPhoto  = 4
	// So many of one kind without a success between them stop the run.
	inARow = 3
)

// StopReason says why a run stops: no other request can work now.
type StopReason string

// The reasons.
const (
	StopAuth         StopReason = "auth"         // the key is refused
	StopNoCredit     StopReason = "noCredit"     // the account has no money left
	StopNoModel      StopReason = "noModel"      // the model is gone
	StopRedirect     StopReason = "redirect"     // the address leads elsewhere
	StopLongWait     StopReason = "longWait"     // the provider asks to wait too long
	StopNotAccepting StopReason = "notAccepting" // no success for 10 minutes
	StopGivingUp     StopReason = "givingUp"     // photos in a row used up their tries
	StopNoAnswer     StopReason = "noAnswer"     // requests in a row got no answer
	StopRefused      StopReason = "refused"      // the provider no longer takes the request: test again
)

// StopError ends a run.
type StopError struct {
	Reason StopReason
	Wait   time.Duration // that the provider asks for, with StopLongWait
	Err    *Error        // the request that decided it, or nil
}

func (e *StopError) Error() string { return "llm: the run stops: " + string(e.Reason) }

// Unwrap returns the failed request.
func (e *StopError) Unwrap() error {
	if e.Err == nil {
		return nil
	}
	return e.Err
}

// Clock is the time as a Gate sees it.
type Clock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Gate decides for the workers of one run when a request may be sent, whether it
// is tried again and when the run stops. A run that goes on after a pause takes a
// new Gate.
//
// For each photo, a worker takes a Try and repeats: Enter, reserve, send, Done,
// until Done asks for no retry. Before each new try the old hold is released and
// a new one taken. A worker that entered and sends nothing calls Leave.
type Gate struct {
	clock  Clock
	random func() float64

	mu      sync.Mutex
	workers int
	limit   int           // requests that may be out, halved by rate limits
	out     int           // requests that are out
	changed chan struct{} // closed and replaced when a waiter should look again

	pausedUntil  time.Time // no worker sends before this
	rateStreak   int       // rounds of rate limits without a success
	rates        []time.Time
	failingSince time.Time // start of the first failed request since a success
	unanswered   int
	refused      int
	givenUp      int
	stopped      *StopError
}

// NewGate returns the gate for that many workers.
func NewGate(workers int) *Gate { return NewGateWithClock(workers, systemClock{}) }

// NewGateWithClock is NewGate for tests that must not wait.
func NewGateWithClock(workers int, clock Clock) *Gate {
	workers = max(workers, 1)
	return &Gate{clock: clock, random: rand.Float64, workers: workers, limit: workers, changed: make(chan struct{})}
}

// Try is the attempts at one photo, or group. One goroutine uses it.
type Try struct {
	gate      *Gate
	failures  int // that count against the photo
	notBefore time.Time
	entered   bool
	sentAt    time.Time
}

// Try starts the attempts at the next photo.
func (g *Gate) Try() *Try { return &Try{gate: g} }

// Enter waits until a request may be sent. It returns ctx's error when the job
// is stopped or paused, and a *StopError when the run has stopped.
func (t *Try) Enter(ctx context.Context) error {
	g := t.gate
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		g.mu.Lock()
		now := g.clock.Now()
		if g.stopped == nil && g.expired(now) {
			g.stopLocked(&StopError{Reason: StopNotAccepting})
		}
		if g.stopped != nil {
			stopped := g.stopped
			g.mu.Unlock()
			return stopped
		}
		wake := g.pausedUntil
		if t.notBefore.After(wake) {
			wake = t.notBefore
		}
		var timer <-chan time.Time
		switch {
		case wake.After(now):
			wait := wake.Sub(now)
			if !g.failingSince.IsZero() {
				wait = min(wait, g.failingSince.Add(noSuccessLimit).Sub(now))
			}
			timer = g.clock.After(wait)
		case g.out < g.limit:
			g.out++
			t.entered, t.sentAt = true, now
			g.mu.Unlock()
			return nil
		}
		changed := g.changed
		g.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		case <-timer: // nil while waiting for a place
		}
	}
}

// Leave gives the place back without an outcome.
func (t *Try) Leave() {
	t.gate.mu.Lock()
	defer t.gate.mu.Unlock()
	t.leaveLocked()
}

func (t *Try) leaveLocked() {
	if t.entered {
		t.entered = false
		t.gate.out--
		t.gate.wakeLocked()
	}
}

// Done takes the outcome of the request. retry says to try this photo again. A
// stop is a *StopError: the run ends, and this photo is not to blame.
func (t *Try) Done(err error) (retry bool, stop error) {
	g := t.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	started := t.sentAt
	t.leaveLocked()

	if err == nil {
		g.failingSince, g.rateStreak, g.unanswered, g.refused, g.givenUp = time.Time{}, 0, 0, 0, 0
		return false, nil
	}
	if g.stopped != nil {
		return false, g.stopped
	}
	var failed *Error
	// A request cut off because the job ends says nothing about the provider.
	if errors.Is(err, context.Canceled) || !errors.As(err, &failed) {
		return false, nil
	}

	now := g.clock.Now()
	reason := StopReason("")
	switch {
	case failed.RetryAfter > maxAskedWait:
		reason = StopLongWait
	case failed.Kind == Auth:
		reason = StopAuth
	case failed.Kind == NoCredit:
		reason = StopNoCredit
	case failed.Kind == NoModel:
		reason = StopNoModel
	case failed.Kind == Redirect:
		reason = StopRedirect
	case failed.Kind == RateLimit:
		g.failedAt(started)
		g.rateLimited(now, failed.RetryAfter)
		retry = true
	case failed.Kind == Unavailable || failed.Kind == Unreachable:
		g.failedAt(started)
		t.failures++
		if t.failures < triesPerPhoto {
			t.notBefore = now.Add(g.wait(t.failures, failed.RetryAfter))
			retry = true
		} else if g.givenUp++; g.givenUp >= inARow {
			reason = StopGivingUp
		}
	case failed.Kind == Unknown:
		g.failedAt(started)
		if g.unanswered++; g.unanswered >= inARow {
			reason = StopNoAnswer
		}
	case failed.Kind == BadRequest:
		if g.refused++; g.refused >= inARow || DialectField(failed.Param) != "" {
			reason = StopRefused
		}
	}
	if reason == "" && g.expired(now) {
		reason = StopNotAccepting
	}
	if reason != "" {
		g.stopLocked(&StopError{Reason: reason, Wait: failed.RetryAfter, Err: failed})
		return false, g.stopped
	}
	g.wakeLocked()
	return retry, nil
}

// failedAt remembers since when nothing has worked.
func (g *Gate) failedAt(started time.Time) {
	if g.failingSince.IsZero() {
		g.failingSince = started
	}
}

func (g *Gate) expired(now time.Time) bool {
	return !g.failingSince.IsZero() && now.Sub(g.failingSince) >= noSuccessLimit
}

// rateLimited pauses all workers, and halves their number once after three rate
// limits in a minute. Limits that arrive during a pause are the same round.
func (g *Gate) rateLimited(now time.Time, asked time.Duration) {
	if !now.Before(g.pausedUntil) {
		g.rateStreak++
	}
	if until := now.Add(g.wait(g.rateStreak, asked)); until.After(g.pausedUntil) {
		g.pausedUntil = until
	}
	g.rates = slices.DeleteFunc(g.rates, func(at time.Time) bool { return now.Sub(at) >= rateWindow })
	g.rates = append(g.rates, now)
	half := max(g.workers/2, 1)
	if len(g.rates) >= ratesToHalve && g.limit > half {
		g.limit = half
		if logger.Log != nil {
			logger.Log.Debug("llm: fewer requests at once after rate limits", "limit", half)
		}
	}
}

// wait is what the provider asks for, else 2, 4, 8, … up to 60 s, and up to a
// quarter more at random.
func (g *Gate) wait(n int, asked time.Duration) time.Duration {
	d := asked
	if d <= 0 {
		d = min(firstWait<<min(max(n-1, 0), 10), longestWait)
	}
	return d + time.Duration(float64(d)*jitterShare*g.random())
}

func (g *Gate) stopLocked(stop *StopError) {
	g.stopped = stop
	if logger.Log != nil {
		logger.Log.Debug("llm: the run stops", "reason", stop.Reason)
	}
	g.wakeLocked()
}

func (g *Gate) wakeLocked() {
	close(g.changed)
	g.changed = make(chan struct{})
}
