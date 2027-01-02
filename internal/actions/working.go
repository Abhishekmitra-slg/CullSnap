package actions

import (
	"context"
	"sync"
)

// The tools that start work on this computer. None of them stops work that it
// did not start.

// The kinds of work a caller starts.
const (
	workAnalysis = "analysis"
	workSearch   = "search"
)

type startedResult struct {
	Status string `json:"status" sees:"-"` // "started"; jobs_list says how far it is
}

type stopResult struct {
	Stopped bool `json:"stopped" sees:"-"` // false if nothing of this caller was running
}

// work keeps how to stop what each caller started.
type work struct {
	mu    sync.Mutex
	stops map[string]map[string]func() bool // by caller id and kind
}

func (w *work) keep(caller, kind string, stop func() bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stops == nil {
		w.stops = map[string]map[string]func() bool{}
	}
	if w.stops[caller] == nil {
		w.stops[caller] = map[string]func() bool{}
	}
	// The one before has ended, as a second of its kind is answered busy.
	w.stops[caller][kind] = stop
}

// stop ends all work of a caller and reports whether any of it still ran.
func (w *work) stop(caller string) (stopped bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, stop := range w.stops[caller] {
		stopped = stop() || stopped
	}
	delete(w.stops, caller)
	return stopped
}

func (r reader) analyze(ctx context.Context, c *Call, _ noParams) (startedResult, error) {
	stop, err := r.library.StartAnalysis(ctx, c.Folder)
	if err != nil {
		return startedResult{}, err
	}
	r.work.keep(c.Caller.ID, workAnalysis, stop)
	return startedResult{Status: "started"}, nil
}

func (r reader) findSimilar(ctx context.Context, c *Call, _ noParams) (startedResult, error) {
	stop, err := r.library.FindSimilar(ctx, c.Folder)
	if err != nil {
		return startedResult{}, err
	}
	r.work.keep(c.Caller.ID, workSearch, stop)
	return startedResult{Status: "started"}, nil
}

func (r reader) stopWork(_ context.Context, c *Call, _ noParams) (stopResult, error) {
	return stopResult{Stopped: r.work.stop(c.Caller.ID)}, nil
}
