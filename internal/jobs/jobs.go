// Package jobs lists the work that runs in the background.
//
// The window could collect this from the events of the single tasks, but it would
// lose it when the page reloads, and each task would need its own listener. So the
// backend keeps one list and sends it as a whole.
package jobs

import (
	"cmp"
	"context"
	"cullsnap/internal/logger"
	"errors"
	"slices"
	"sync"
	"time"
)

// State says how far a job is, or how it ended.
type State string

// The states of a job. The first three are running ones.
const (
	Running   State = "running"
	Stopping  State = "stopping"
	Pausing   State = "pausing"
	Paused    State = "paused" // ended on request, to be started again
	Done      State = "done"
	Partial   State = "partial" // reached its end, but a part of it failed
	Failed    State = "failed"  // did not finish
	Cancelled State = "cancelled"
)

const (
	// keepFinished is how many finished jobs stay in the list.
	keepFinished = 20
	// sendInterval keeps the list from being sent more than four times a second.
	sendInterval = 250 * time.Millisecond
	// generalFailure stands for an error that was not written for the user.
	generalFailure = "Something went wrong. Details are in the log."
)

var errPanicked = errors.New("the work stopped because of an unexpected error")

// userMessage is implemented by errors that are written to be shown as they are.
type userMessage interface{ UserMessage() string }

// itemFailure is a message of ReportFailures.
type itemFailure string

func (e itemFailure) Error() string { return string(e) }

// UserMessage makes the job show the message as it stands.
func (e itemFailure) UserMessage() string { return string(e) }

// ReportFailures records that some or all of a job's items failed. With nothing
// that worked the job has failed, otherwise it is partly done. After a cancel, the
// deferred Finish decides, so that it isn't reported as a failure.
func (h *Handle) ReportFailures(ctx context.Context, succeeded int, message string) {
	if succeeded == 0 && ctx.Err() == nil {
		h.End(itemFailure(message))
		return
	}
	h.Problem(message)
}

// Job describes one piece of work. It holds no photos and no results.
type Job struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	// Dir is the folder that the work is about, or "". It can be a subfolder of the
	// open folder, so don't compare the two for equality.
	Dir     string `json:"dir"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"` // 0: unknown
	Unit    string `json:"unit"`  // what Done and Total count: "photos", "bytes", ...
	Step    string `json:"step"`
	State   State  `json:"state"`
	Message string `json:"message"` // what failed
	CanStop bool   `json:"canStop"`
	// CanPause is only set for work that skips what it has done when started again.
	CanPause bool  `json:"canPause"`
	Started  int64 `json:"started"` // Unix milliseconds
	Ended    int64 `json:"ended"`   // Unix milliseconds, 0 while running
	// Destination names who the work is sending to right now, such as an AI
	// provider. It is "" while nothing leaves the computer.
	Destination string `json:"destination,omitempty"`
	// DestinationNearby says that the destination is a program on this computer
	// or in the network, not a company on the internet.
	DestinationNearby bool `json:"destinationNearby,omitempty"`
}

// List holds the running jobs and the last finished ones. The zero value is ready
// to use and sends nothing.
type List struct {
	// Notify receives the whole list after it changed. Set it before the first
	// Start. Calls never overlap.
	Notify func([]Job)

	mu       sync.Mutex
	running  []*Handle
	finished []Job // oldest first
	lastID   int64
	pending  bool // a send is scheduled or running
	changed  bool // since the running send took its copy
	lastSent time.Time
	interval time.Duration // sendInterval if 0, so that tests can shorten it
}

// Handle is how a piece of work reports about itself. All methods may be called on
// a nil Handle, which does nothing, so that code can run outside of a job.
type Handle struct {
	list    *List
	job     Job // guarded by list.mu
	stop    context.CancelFunc
	problem string // guarded by list.mu
	ended   bool   // guarded by list.mu
}

// Start adds a running job. stop may be nil for work that can't be stopped. The
// caller must end the job on every path, best with a deferred Finish.
func (l *List) Start(kind, dir, unit string, stop context.CancelFunc) *Handle {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lastID++
	h := &Handle{list: l, stop: stop, job: Job{
		ID:      l.lastID,
		Kind:    kind,
		Dir:     dir,
		Unit:    unit,
		State:   Running,
		CanStop: stop != nil,
		Started: time.Now().UnixMilli(),
	}}
	l.running = append(l.running, h)
	logger.Log.Debug("jobs: started", "id", h.job.ID, "kind", kind, "dir", dir)
	l.scheduleLocked()
	return h
}

// Jobs returns the finished and the running jobs, oldest first.
func (l *List) Jobs() []Job {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.snapshotLocked()
}

// AllowPause says that the work keeps its results when it is cut short and skips
// them when started again, so that stopping it loses nothing. There is no second kind
// of waiting: a paused job has ended and holds no memory.
func (h *Handle) AllowPause() {
	if h == nil {
		return
	}
	h.list.mu.Lock()
	defer h.list.mu.Unlock()
	if h.ended || h.stop == nil {
		return
	}
	h.job.CanPause = true
	h.list.scheduleLocked()
}

// Pause stops a running job that allows it, which then ends as paused. Like Stop, it
// does nothing for other jobs.
func (l *List) Pause(id int64) {
	l.end(id, Pausing, func(j Job) bool { return j.CanPause && j.State == Running })
}

// Stop asks a running job to stop. It is no error if it has ended or can't be
// stopped, because the window may act on an older list.
func (l *List) Stop(id int64) {
	// A job that is pausing can still be stopped for good.
	l.end(id, Stopping, func(j Job) bool { return j.State == Running || j.State == Pausing })
}

// end cancels a running job that may be cancelled, and puts it into state meanwhile.
func (l *List) end(id int64, state State, may func(Job) bool) {
	l.mu.Lock()
	var stop context.CancelFunc
	for _, h := range l.running {
		if h.job.ID == id && h.stop != nil && may(h.job) {
			h.job.State = state
			stop = h.stop
			l.scheduleLocked()
		}
	}
	l.mu.Unlock()
	if stop != nil {
		logger.Log.Info("jobs: cancel requested", "id", id, "state", state)
		stop() // without the lock, because it may report back
	}
}

// Progress records how far the work is. total is 0 if unknown.
func (h *Handle) Progress(done, total int64, step string) {
	if h == nil {
		return
	}
	h.list.mu.Lock()
	defer h.list.mu.Unlock()
	if h.ended || (h.job.Done == done && h.job.Total == total && h.job.Step == step) {
		return
	}
	h.job.Done, h.job.Total, h.job.Step = done, total, step
	h.list.scheduleLocked()
}

// Problem records that a part of the work failed while the rest goes on. If the work
// reaches its end, the job is then partial with this message, which is shown as it
// is. The last message counts.
func (h *Handle) Problem(message string) {
	if h == nil {
		return
	}
	h.list.mu.Lock()
	defer h.list.mu.Unlock()
	h.problem = message
}

// SetDestination records who the work is sending to right now, or "" for nobody,
// and whether that is nearby.
func (h *Handle) SetDestination(name string, nearby bool) {
	if h == nil {
		return
	}
	h.list.mu.Lock()
	defer h.list.mu.Unlock()
	if h.ended || h.job.Destination == name && h.job.DestinationNearby == nearby {
		return
	}
	h.job.Destination, h.job.DestinationNearby = name, nearby
	h.list.scheduleLocked()
}

// Pausing reports whether the job was asked to pause and was not stopped since, so
// that the work knows whether to keep what it needs to go on.
func (h *Handle) Pausing() bool {
	if h == nil {
		return false
	}
	h.list.mu.Lock()
	defer h.list.mu.Unlock()
	return h.job.State == Pausing
}

// Finish ends the job with the result of the function that does the work, which
// may also end by a panic. Defer it directly. A cancelled context counts as a
// cancel, whatever the result: work that is cut short may return no error, or one
// that only follows from the cut, such as a helper that was killed.
func (h *Handle) Finish(ctx context.Context, err *error) {
	if recovered := recover(); recovered != nil {
		h.End(errPanicked)
		panic(recovered) // the caller's own handler reports it
	}
	var result error
	if err != nil {
		result = *err
	}
	if ctx.Err() != nil {
		if result != nil {
			logger.Log.Debug("jobs: error after a cancel", "id", h.id(), "error", result)
		}
		result = context.Canceled
	}
	h.End(result)
}

// id returns the job's ID, which never changes.
func (h *Handle) id() int64 {
	if h == nil {
		return 0
	}
	return h.job.ID
}

// End ends the job. Only the first call counts.
func (h *Handle) End(err error) {
	if h == nil {
		return
	}
	l := h.list
	l.mu.Lock()
	defer l.mu.Unlock()
	if h.ended {
		return
	}
	h.ended = true

	var shown userMessage
	switch {
	case h.job.State == Pausing && err != nil:
		h.job.State = Paused
	case errors.Is(err, context.Canceled), err != nil && h.job.State == Stopping:
		h.job.State = Cancelled
	case errors.As(err, &shown):
		h.job.State, h.job.Message = Failed, shown.UserMessage()
	case err != nil:
		h.job.State, h.job.Message = Failed, generalFailure
		logger.Log.Error("jobs: failed", "id", h.job.ID, "kind", h.job.Kind, "error", err)
	case h.problem != "":
		h.job.State, h.job.Message = Partial, h.problem
	default:
		h.job.State = Done
	}
	h.job.CanStop, h.job.CanPause = false, false
	h.job.Destination, h.job.DestinationNearby = "", false
	h.job.Ended = time.Now().UnixMilli()
	logger.Log.Debug("jobs: ended", "id", h.job.ID, "kind", h.job.Kind, "state", h.job.State)

	l.running = slices.DeleteFunc(l.running, func(other *Handle) bool { return other == h })
	l.finished = append(l.finished, h.job)
	if extra := len(l.finished) - keepFinished; extra > 0 {
		l.finished = slices.Delete(l.finished, 0, extra)
	}
	l.scheduleLocked()
}

func (l *List) snapshotLocked() []Job {
	all := make([]Job, 0, len(l.finished)+len(l.running))
	all = append(all, l.finished...)
	for _, h := range l.running {
		all = append(all, h.job)
	}
	slices.SortFunc(all, func(a, b Job) int { return cmp.Compare(a.ID, b.ID) })
	return all
}

// scheduleLocked sends the list soon. A timer exists only while there is a change
// to send, so an idle app sends nothing and keeps nothing running.
func (l *List) scheduleLocked() {
	if l.Notify == nil {
		return
	}
	if l.pending {
		l.changed = true
		return
	}
	l.pending = true
	interval := l.interval
	if interval == 0 {
		interval = sendInterval
	}
	time.AfterFunc(max(0, interval-time.Since(l.lastSent)), l.send)
}

func (l *List) send() {
	l.mu.Lock()
	jobs := l.snapshotLocked()
	l.changed = false
	l.mu.Unlock()

	l.Notify(jobs)

	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending = false
	l.lastSent = time.Now()
	if l.changed {
		l.scheduleLocked()
	}
}
