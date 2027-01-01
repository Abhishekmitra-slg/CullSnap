package review

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/logger"
	"slices"
	"strconv"
	"sync"
	"time"
)

// requestLife is how long a request waits for the person.
const requestLife = 30 * time.Minute

// Requests are the steps that callers have asked the person to take. They are
// kept in memory only: a request ends with the conversation or connection that
// made it.
type Requests struct {
	mu     sync.Mutex
	last   int
	byID   map[string]*request
	change chan struct{} // closed and replaced when any request changes
	now    func() time.Time
}

type request struct {
	caller, kind string
	state        string
	outcome      string
	made         time.Time
}

// NewRequests returns an empty list.
func NewRequests() *Requests {
	return &Requests{byID: map[string]*request{}, change: make(chan struct{}), now: time.Now}
}

// open reports whether the caller can still expect something to happen.
func open(state string) bool {
	return state == actions.RequestWaiting || state == actions.RequestRunning
}

// expire ends a request that has waited too long. r.mu must be held.
func (r *Requests) expire(q *request) {
	if q.state == actions.RequestWaiting && r.now().Sub(q.made) >= requestLife {
		q.state = actions.RequestExpired
	}
}

// Add notes a new request and returns its id. A caller has one open request of a
// kind: a second one is refused with the id of the first.
func (r *Requests) Add(caller, kind string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, q := range r.byID {
		if r.expire(q); q.caller == caller && q.kind == kind && open(q.state) {
			return "", actions.Errorf(actions.CodeRefused, "request %s of this kind is still open", id)
		}
	}
	r.last++
	id := "r" + strconv.Itoa(r.last)
	r.byID[id] = &request{caller: caller, kind: kind, state: actions.RequestWaiting, made: r.now()}
	logger.Log.Debug("review: request", "id", id, "caller", caller, "kind", kind)
	return id, nil
}

// next lists the states a request can go to from each open one.
var next = map[string][]string{
	actions.RequestWaiting: {actions.RequestRunning, actions.RequestDone, actions.RequestDeclined, actions.RequestFailed},
	actions.RequestRunning: {actions.RequestDone, actions.RequestFailed},
}

// Answer records what became of a request. outcome is CullSnap's own words and
// names no file, folder or person. It reports whether the request could still be
// answered so: an answer that comes late or twice changes nothing.
func (r *Requests) Answer(id, state, outcome string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	q, ok := r.byID[id]
	if !ok {
		return false
	}
	if r.expire(q); !slices.Contains(next[q.state], state) {
		return false
	}
	q.state, q.outcome = state, outcome
	r.changed()
	return true
}

// Close ends the open requests of a caller, whose folder or conversation is
// closed. Work that runs already keeps running and can still be answered.
func (r *Requests) Close(caller string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, q := range r.byID {
		if q.caller == caller && q.state == actions.RequestWaiting {
			q.state = actions.RequestClosed
		}
	}
	r.changed()
}

// changed wakes whoever waits. r.mu must be held.
func (r *Requests) changed() {
	close(r.change)
	r.change = make(chan struct{})
}

// Wait returns a request of a caller. While it is open, it waits up to wait for
// it to end.
func (r *Requests) Wait(ctx context.Context, caller, id string, wait time.Duration) (actions.Request, error) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	over := wait <= 0
	for {
		r.mu.Lock()
		q, ok := r.byID[id]
		if !ok || q.caller != caller {
			r.mu.Unlock()
			return actions.Request{}, actions.Errorf(actions.CodeInvalid, "there is no such request")
		}
		r.expire(q)
		answer, change := actions.Request{State: q.state, Outcome: q.outcome}, r.change
		r.mu.Unlock()
		if !open(answer.State) || over || ctx.Err() != nil {
			return answer, nil
		}
		select {
		case <-change:
		case <-timer.C:
			over = true
		case <-ctx.Done():
		}
	}
}
