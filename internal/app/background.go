package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"errors"
	"sync"
	"time"
)

// shutdownTimeout limits how long quitting waits for work that is winding down. The
// window is closed by then, so this only delays the end of the process.
const shutdownTimeout = 15 * time.Second

var (
	errShuttingDown  = errors.New("CullSnap is closing")
	errStartupFailed = errors.New("CullSnap did not start correctly. Restart it and try again")
)

// backgroundWork keeps track of everything that must be over before the database
// closes. The zero value is ready to use.
type backgroundWork struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	closing bool
}

// add registers one piece of work, unless the app is closing.
func (b *backgroundWork) add() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing {
		return false
	}
	b.wg.Add(1)
	return true
}

// close refuses new work.
func (b *backgroundWork) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closing = true
}

// wait reports whether all work ended before ctx was done. Call close first.
func (b *backgroundWork) wait(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// waitReady blocks until Startup is over. The window can call methods earlier, when
// the fields that Startup sets are still nil. Tests that skip Startup do not wait.
func (a *App) waitReady() error {
	if a.ready != nil {
		<-a.ready
	}
	return a.startupErr
}

// begin opens a method that the window calls and that takes time or needs what Startup
// sets up. The context ends when the app closes. The caller must defer end with a
// pointer to its named error result: a panic becomes that error, because Wails would
// otherwise never answer the window, which then waits forever.
func (a *App) begin(what string) (ctx context.Context, end func(err *error), err error) {
	if err := a.waitReady(); err != nil {
		return nil, nil, err
	}
	if !a.work.add() {
		return nil, nil, errShuttingDown
	}
	logger.Log.Debug("app: work started", "what", what)
	return a.appContext(), func(err *error) {
		defer a.work.wg.Done()
		if recovered := recover(); recovered != nil {
			*err = safely.Error(what, recovered)
		}
		logger.Log.Debug("app: work ended", "what", what)
	}, nil
}

// runInBackground starts fn in a goroutine that Shutdown waits for. fn must return soon
// after its context ends. It returns false if the app is closing. A panic is logged and
// passed to onPanic, which may be nil, instead of ending the app.
func (a *App) runInBackground(what string, fn func(ctx context.Context), onPanic func(err error)) bool {
	if !a.work.add() {
		return false
	}
	ctx := a.appContext()
	go func() {
		defer a.work.wg.Done()
		err := safely.Do(what, func() error {
			fn(ctx)
			return nil
		})
		if err != nil && onPanic != nil {
			onPanic(err)
		}
	}()
	return true
}

func (a *App) appContext() context.Context {
	if a.ctx == nil {
		return context.Background() // tests that skip Startup
	}
	return a.ctx
}

// emit sends an event to the window. After Shutdown began there is no window left.
func (a *App) emit(name string, data ...any) {
	if a.emitEvent == nil || a.appContext().Err() != nil {
		return
	}
	a.emitEvent(name, data...)
}
