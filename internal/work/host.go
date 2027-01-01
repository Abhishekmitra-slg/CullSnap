// Package work keeps the work of the running app: what the window may start and
// when, what Shutdown waits for, and the events that go to the window. Services
// of the backend use it, so that all of them stop the same way.
package work

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"errors"
	"sync"
)

// The errors of work that can't begin. Their words reach the person.
var (
	ErrShuttingDown  = errors.New("CullSnap is closing")
	ErrStartupFailed = errors.New("CullSnap did not start correctly. Restart it and try again")
)

// Host keeps track of everything that must be over before the database closes.
// The zero value is ready to use: it does not wait for a start, its context never
// ends and its events go nowhere, which is what tests that skip Startup need.
//
// Hold, Start, SetEmitter and Started belong to startup. Call them before other
// goroutines use the host, or before Started where Hold makes them wait.
type Host struct {
	mu      sync.Mutex
	wg      sync.WaitGroup
	closing bool

	ready      chan struct{} // closed when startup is over, see Hold
	startupErr error
	ctx        context.Context
	cancel     context.CancelFunc
	emit       func(name string, data ...any)
}

// Hold makes work that begins wait until Started. Call it before the window opens,
// since the window can call methods while startup still runs.
func (h *Host) Hold() { h.ready = make(chan struct{}) }

// Start gives the host the context that work runs in, which Cancel ends, and the
// way to the window. A nil emit leaves the way as it is.
func (h *Host) Start(parent context.Context, emit func(name string, data ...any)) {
	h.ctx, h.cancel = context.WithCancel(parent)
	if emit != nil {
		h.emit = emit
	}
}

// SetEmitter sets the way to the window.
func (h *Host) SetEmitter(emit func(name string, data ...any)) { h.emit = emit }

// Started ends the wait that Hold began. With an error, no work begins.
func (h *Host) Started(err error) {
	if err != nil {
		h.startupErr = ErrStartupFailed
	}
	if h.ready != nil {
		close(h.ready)
	}
}

// WaitStarted blocks until startup is over. The window can call methods earlier,
// when what startup sets up is not there yet.
func (h *Host) WaitStarted() error {
	if h.ready != nil {
		<-h.ready
	}
	return h.startupErr
}

// register adds one piece of work, unless the host is closing.
func (h *Host) register() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return false
	}
	h.wg.Add(1)
	return true
}

// Begin opens a method that the window calls and that takes time or needs what
// startup sets up. The context ends when the app closes. The caller must defer end
// with a pointer to its named error result: a panic becomes that error, because
// Wails would otherwise never answer the window, which then waits forever.
func (h *Host) Begin(what string) (ctx context.Context, end func(err *error), err error) {
	if err := h.WaitStarted(); err != nil {
		return nil, nil, err
	}
	if !h.register() {
		return nil, nil, ErrShuttingDown
	}
	logger.Log.Debug("app: work started", "what", what)
	return h.Context(), func(err *error) {
		defer h.wg.Done()
		if recovered := recover(); recovered != nil {
			*err = safely.Error(what, recovered)
		}
		logger.Log.Debug("app: work ended", "what", what)
	}, nil
}

// Go starts fn in a goroutine that Wait waits for. fn must return soon after its
// context ends. It returns false if the app is closing. A panic is logged and
// passed to onPanic, which may be nil, instead of ending the app.
func (h *Host) Go(what string, fn func(ctx context.Context), onPanic func(err error)) bool {
	if !h.register() {
		return false
	}
	ctx := h.Context()
	go func() {
		defer h.wg.Done()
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

// Context is the context that work runs in.
func (h *Host) Context() context.Context {
	if h.ctx == nil {
		return context.Background()
	}
	return h.ctx
}

// Emit sends an event to the window. Once the context has ended there is no window
// left.
func (h *Host) Emit(name string, data ...any) {
	if h.emit == nil || h.Context().Err() != nil {
		return
	}
	h.emit(name, data...)
}

// Close refuses new work.
func (h *Host) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closing = true
}

// AwaitStart waits for Started for as long as ctx lasts, so that Shutdown does not
// hang on a startup that does. It reports whether startup is over.
func (h *Host) AwaitStart(ctx context.Context) bool {
	if h.ready == nil {
		return true
	}
	select {
	case <-h.ready:
		return true
	case <-ctx.Done():
		return false
	}
}

// Cancel ends the context of all work.
func (h *Host) Cancel() {
	if h.cancel != nil {
		h.cancel()
	}
}

// Wait reports whether all work ended before ctx was done. Call Close first.
func (h *Host) Wait(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}
