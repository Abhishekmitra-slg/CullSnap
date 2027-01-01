package app

import (
	"context"
	"cullsnap/internal/work"
	"time"
)

// shutdownTimeout limits how long quitting waits for work that is winding down. The
// window is closed by then, so this only delays the end of the process.
const shutdownTimeout = 15 * time.Second

var (
	errShuttingDown  = work.ErrShuttingDown
	errStartupFailed = work.ErrStartupFailed
)

// waitReady blocks until Startup is over, see work.Host.WaitStarted.
func (a *App) waitReady() error { return a.work.WaitStarted() }

// begin opens a method that the window calls and that takes time, see
// work.Host.Begin. The caller must defer end with a pointer to its named error.
func (a *App) begin(what string) (ctx context.Context, end func(err *error), err error) {
	return a.work.Begin(what)
}

// runInBackground starts fn in a goroutine that Shutdown waits for, see
// work.Host.Go.
func (a *App) runInBackground(what string, fn func(ctx context.Context), onPanic func(err error)) bool {
	return a.work.Go(what, fn, onPanic)
}

func (a *App) appContext() context.Context { return a.work.Context() }

// emit sends an event to the window. After Shutdown began there is no window left.
func (a *App) emit(name string, data ...any) { a.work.Emit(name, data...) }
