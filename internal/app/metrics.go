package app

import (
	"context"
	"cullsnap/internal/logger"
	"fmt"
	"sync"
	"time"
)

const (
	metricsInterval = time.Second
	// The window asks again every few seconds while it shows the figures. A page that
	// was reloaded never says that it stopped looking.
	metricsPatience = 10 * time.Second
)

// metricsWatch is the one sender of system figures, which only runs while they are shown.
type metricsWatch struct {
	mu       sync.Mutex
	lastSeen time.Time
	stop     context.CancelFunc // nil while nothing is sent
	run      int                // tells a stopped sender from the one that followed it
}

// WatchMetrics starts (on) or stops the "sys-metrics" events. Reading the figures costs
// a little all the time, so the window asks for them only while Settings shows them, and
// repeats the call as a sign of life: after ten seconds without one they stop.
func (a *App) WatchMetrics(on bool) (err error) {
	_, end, err := a.begin("watch metrics")
	if err != nil {
		return fmt.Errorf("failed to watch the system figures: %w", err)
	}
	defer end(&err)

	w := &a.metrics
	w.mu.Lock()
	defer w.mu.Unlock()

	if !on {
		w.halt()
		return nil
	}
	w.lastSeen = time.Now()
	if w.stop != nil {
		return nil
	}

	ctx, cancel := context.WithCancel(a.appContext())
	w.run++
	run := w.run
	w.stop = cancel
	logger.Log.Debug("app: sending system metrics")
	started := a.runInBackground("system metrics", func(context.Context) {
		defer cancel()
		a.emitSystemMetrics(ctx, metricsInterval, func() bool { return w.wanted(run, time.Now()) })
		logger.Log.Debug("app: system metrics stopped")
	}, nil)
	if !started {
		w.halt()
	}
	return nil
}

// halt stops the sender. The caller holds mu.
func (w *metricsWatch) halt() {
	if w.stop != nil {
		w.stop()
		w.stop = nil
	}
}

// wanted reports whether the sender of this run should go on, and forgets it if not.
func (w *metricsWatch) wanted(run int, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if run != w.run || w.stop == nil {
		return false
	}
	if now.Sub(w.lastSeen) > metricsPatience {
		w.halt()
		return false
	}
	return true
}
