package review

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/logger"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The limits of requests. They are not settings: they keep a caller from
// wearing the person down with cards.
const (
	openRequests = 3 // of one caller at a time

	// An assistant's request belongs to a conversation, a connected program's
	// waits until the person comes back.
	assistantLife = 30 * time.Minute
	programLife   = 24 * time.Hour

	perTurn   = 10 // of an assistant
	perHour   = 20 // of a connected program
	noFor     = time.Hour
	keptEnded = programLife // how long an ended request is remembered
)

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

// NewRequest is what a caller asks for.
type NewRequest struct {
	Caller string
	// Outside is a program of the person's own, which has no turns.
	Outside bool
	Turn    int64 // of an assistant: the turn's run
	Detail
}

// Detail is what the window needs to put a request before the person. It holds
// paths and stays inside CullSnap.
type Detail struct {
	Kind   string
	Folder string
	Files  []string // what it is about, if it is about files
	Count  int      // the photos it is about, 0 if that is not known
	Scope  string   // of a paid analysis
	Reason string   // the caller's words, never CullSnap's
	People []int    // the numbers of the people it is about
	Value  string   // what a setting should become
	Name   string   // one that the person wrote
}

// Waiting is a request that the person has not answered.
type Waiting struct {
	ID, Caller string
	Made       time.Time
	Detail
}

type request struct {
	NewRequest
	state   string
	outcome string
	made    time.Time
	refused time.Time // when the person said no
	over    bool      // its conversation has ended
}

// NewRequests returns an empty list.
func NewRequests() *Requests {
	return &Requests{byID: map[string]*request{}, change: make(chan struct{}), now: time.Now}
}

// open reports whether the caller can still expect something to happen.
func open(state string) bool {
	return state == actions.RequestWaiting || state == actions.RequestRunning
}

func (q *request) life() time.Duration {
	if q.Outside {
		return programLife
	}
	return assistantLife
}

// expire ends a request that has waited too long. r.mu must be held.
func (r *Requests) expire(q *request) {
	if q.state == actions.RequestWaiting && r.now().Sub(q.made) >= q.life() {
		q.state = actions.RequestExpired
	}
}

// group is what a "no" to one kind also says no to.
func group(kind string) string {
	if kind == actions.AskRejects || kind == actions.AskSimilar {
		return "move"
	}
	return kind
}

// Add notes a new request and returns its id. A caller has one open request of a
// kind, and few in all. What the person declined is not asked again.
func (r *Requests) Add(n NewRequest) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	var waiting, inTurn, inHour int
	for id, q := range r.byID {
		r.expire(q)
		if !open(q.state) && now.Sub(q.made) >= keptEnded && (q.Outside || q.over) {
			delete(r.byID, id)
			continue
		}
		if q.Caller != n.Caller {
			continue
		}
		if open(q.state) {
			if q.Kind == n.Kind {
				return "", actions.Errorf(actions.CodeRefused, "request %s of this kind is still open", id)
			}
			waiting++
		}
		if now.Sub(q.made) < time.Hour {
			inHour++
		}
		if !n.Outside && q.Turn == n.Turn && !q.over {
			inTurn++
		}
		if declined(q, n, now) {
			return "", actions.Errorf(actions.CodeRefused, "declined before: do not ask again")
		}
	}
	switch {
	case waiting >= openRequests:
		return "", actions.Errorf(actions.CodeLimit, "%d requests wait for the person already", waiting)
	case n.Outside && inHour >= perHour:
		return "", actions.Errorf(actions.CodeLimit, "the limit of %d requests an hour is reached", perHour)
	case !n.Outside && inTurn >= perTurn:
		return "", actions.Errorf(actions.CodeLimit, "the limit of %d requests a turn is reached, tell the person", perTurn)
	}
	r.last++
	id := "r" + strconv.Itoa(r.last)
	n.Files = slices.Clone(n.Files)
	r.byID[id] = &request{NewRequest: n, state: actions.RequestWaiting, made: now}
	logger.Log.Debug("review: request", "id", id, "caller", n.Caller, "kind", n.Kind)
	return id, nil
}

// declined reports whether the person's "no" to q also answers n. A program is
// refused the whole group for an hour. An assistant is refused the same kind for
// the rest of the turn, and the same values for the rest of the conversation.
func declined(q *request, n NewRequest, now time.Time) bool {
	if q.state != actions.RequestDeclined {
		return false
	}
	if n.Outside {
		return group(q.Kind) == group(n.Kind) && now.Sub(q.refused) < noFor
	}
	if q.over || q.Kind != n.Kind {
		return false
	}
	return q.Turn == n.Turn || (q.Folder == n.Folder && q.Scope == n.Scope && slices.Equal(q.Files, n.Files) && slices.Equal(q.People, n.People) && q.Name == n.Name)
}

// Waiting returns the requests that the person can still answer, the oldest
// first.
func (r *Requests) Waiting() []Waiting {
	r.mu.Lock()
	defer r.mu.Unlock()
	var waiting []Waiting
	for id, q := range r.byID {
		if r.expire(q); q.state == actions.RequestWaiting {
			waiting = append(waiting, Waiting{ID: id, Caller: q.Caller, Made: q.made, Detail: q.Detail})
		}
	}
	slices.SortFunc(waiting, func(a, b Waiting) int { return cmp.Compare(number(a.ID), number(b.ID)) })
	return waiting
}

func number(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "r"))
	return n
}

// Settle answers as done the waiting requests that a step of the person has
// fulfilled, and returns their ids.
func (r *Requests) Settle(outcome string, fulfilled func(Detail) bool) []string {
	var settled []string
	waiting := r.Waiting()
	for i := range waiting {
		w := &waiting[i]
		if fulfilled(w.Detail) && r.Answer(w.ID, actions.RequestDone, outcome) {
			settled = append(settled, w.ID)
		}
	}
	return settled
}

// next lists the states a request can go to from each open one.
var next = map[string][]string{
	actions.RequestWaiting: {actions.RequestRunning, actions.RequestDone, actions.RequestDeclined, actions.RequestFailed},
	actions.RequestRunning: {actions.RequestDone, actions.RequestFailed},
}

// State returns what became of a request, or "" if it is forgotten.
func (r *Requests) State(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	q, ok := r.byID[id]
	if !ok {
		return ""
	}
	r.expire(q)
	return q.state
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
	if state == actions.RequestDeclined {
		q.refused = r.now()
	}
	r.changed()
	return true
}

// Close ends the open requests of a caller, whose folder or conversation is
// closed. Work that runs already keeps running and can still be answered.
func (r *Requests) Close(caller string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, q := range r.byID {
		if q.Caller != caller {
			continue
		}
		q.over = true
		if q.state == actions.RequestWaiting {
			q.state = actions.RequestClosed
		}
	}
	r.changed()
}

// CloseKinds ends the waiting requests of a caller whose kind the person has
// switched off. The caller can go on, so nothing else of it ends.
func (r *Requests) CloseKinds(caller string, off func(kind string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, q := range r.byID {
		if q.Caller == caller && q.state == actions.RequestWaiting && off(q.Kind) {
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
		if !ok || q.Caller != caller {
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

// ProgramRequestLife is how long a request of a connected program can be
// answered, which its card says.
const ProgramRequestLife = programLife

// AssistantRequestLife is how long a request of an assistant can be answered.
const AssistantRequestLife = assistantLife
