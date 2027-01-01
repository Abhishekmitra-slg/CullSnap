package vlm

import (
	"context"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrEngineUnavailable marks failures to get the inference engine running, as
// opposed to a failure on one photo. Batch callers must stop on it: each start
// attempt can block for minutes, so retrying per photo looks like a hang. A
// manager that is merely shutting down does not count, since that is transient.
var ErrEngineUnavailable = errors.New("vlm: engine unavailable")

// ErrEngineStopped means that somebody stopped the engine on purpose. Work that was
// using it must not start it again, so batch callers must stop on it too.
var ErrEngineStopped = errors.New("vlm: manager: the engine was stopped")

const (
	// engineStopTimeout is how long an engine may take to exit before it is killed.
	engineStopTimeout   = 10 * time.Second
	engineHealthTimeout = 5 * time.Second
)

// ManagerState represents the lifecycle state of the VLM Manager.
type ManagerState int

const (
	StateOff          ManagerState = iota // provider not running
	StateStarting                         // provider.Start in progress
	StateReady                            // provider running, idle
	StateBusy                             // inference in flight
	StateIdle                             // running but idle timer counting down
	StateShuttingDown                     // Stop called, provider.Stop in progress
	StateCrashed                          // provider exited unexpectedly
	StateError                            // unrecoverable error (max restarts exceeded)
)

// String returns a human-readable label for the state.
func (s ManagerState) String() string {
	switch s {
	case StateOff:
		return "off"
	case StateStarting:
		return "starting"
	case StateReady:
		return "ready"
	case StateBusy:
		return "busy"
	case StateIdle:
		return "idle"
	case StateShuttingDown:
		return "shutting_down"
	case StateCrashed:
		return "crashed"
	case StateError:
		return "error"
	default:
		return "unknown"
	}
}

// ManagerEvent is emitted on the events channel whenever the manager changes
// state or something noteworthy occurs.
type ManagerEvent struct {
	Type      string    `json:"type"`
	State     string    `json:"state"`
	Message   string    `json:"message"`
	Details   any       `json:"details,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	// The window shows the model from these events, so each one names it. The
	// keys are those of the status the window asks for.
	ModelName string `json:"modelName"`
	Backend   string `json:"backend"`
}

// ManagerStatus is a point-in-time snapshot of Manager health.
type ManagerStatus struct {
	State        string `json:"state"`
	ModelName    string `json:"model_name"`
	Backend      string `json:"backend"`
	Uptime       string `json:"uptime"`
	RestartCount int    `json:"restart_count"`
	InferCount   int    `json:"infer_count"`
	RAMUsageMB   int64  `json:"ram_usage_mb"`
}

// Manager controls the lifecycle of a VLMProvider: starting, stopping, idle
// timeout, health monitoring, and crash recovery.
type Manager struct {
	mu                 sync.Mutex
	state              ManagerState
	provider           VLMProvider
	config             ManagerConfig
	idleTimer          *time.Timer
	idleTimerID        int // tells the current idle timer from one that was replaced as it fired
	restartCount       int // shown to the user
	crashesInRow       int // since the last answer, limits restarts
	lastCrash          time.Time
	events             chan ManagerEvent
	startedAt          time.Time
	lastInfer          time.Time
	inferCount         int
	stopHealth         context.CancelFunc
	customInstructions string        // sanitized user prompt suffix, sourced from app config
	starting           *startAttempt // start or restart in progress, if any
	stopped            chan struct{} // closed when the stop in progress is done, if any
	run                int           // number of the current engine run, so that a late failure of an earlier one is ignored
	inFlight           int           // photos being processed, during which the engine is not idle
	closed             bool          // set by Close, after which the engine never starts again
}

// startAttempt lets other callers wait for a start or restart, and Stop end it.
type startAttempt struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{} // closed when the attempt is over
	err    error         // result, valid once done is closed
}

var _ describe.Describer = (*Manager)(nil)

// NewManager creates a Manager in StateOff. events may be nil; if non-nil,
// state-change notifications are sent non-blocking.
func NewManager(cfg ManagerConfig, events chan ManagerEvent) *Manager {
	return &Manager{
		state:  StateOff,
		config: cfg,
		events: events,
	}
}

// SetProvider replaces the provider. Must be called before EnsureRunning.
func (m *Manager) SetProvider(p VLMProvider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.provider = p
	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: provider set",
			slog.String("provider", p.Name()),
		)
	}
}

// ReplaceProvider stops the running engine, if any, and switches to p. A nil p
// leaves the manager without a model. Unlike SetProvider it is safe while the
// engine is up: dropping a running provider would orphan its process, which
// holds gigabytes of memory.
func (m *Manager) ReplaceProvider(ctx context.Context, p VLMProvider) error {
	m.mu.Lock()
	if m.state == StateStarting || m.state == StateShuttingDown {
		state := m.state
		m.mu.Unlock()
		return fmt.Errorf("vlm: manager: engine is busy (%s), try again in a moment", state)
	}
	old, attempt := m.provider, m.starting
	finish := m.beginStopLocked() // keeps EnsureRunning from restarting the old engine
	m.mu.Unlock()

	if err := stopProvider(ctx, old, attempt); err != nil && logger.Log != nil {
		logger.Log.Warn("vlm: manager: previous engine did not stop cleanly", slog.Any("error", err))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.provider = p
	finish()
	m.restartCount, m.crashesInRow = 0, 0
	m.emitLocked("state_change", "model changed")
	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: provider replaced", slog.Bool("configured", p != nil))
	}
	return nil
}

// HasProvider reports whether a model has been configured. Callers skip the VLM
// stages when it is false: an optional model that was never installed is not an
// engine failure worth showing to the user.
func (m *Manager) HasProvider() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.provider != nil
}

// State returns the current ManagerState.
func (m *Manager) State() ManagerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Config returns the current ManagerConfig.
func (m *Manager) Config() ManagerConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config
}

// UpdateConfig changes the current config with change, which must not call the manager.
// Taking a function keeps two callers that change different values from undoing each
// other. A running engine follows the new idle settings at once.
func (m *Manager) UpdateConfig(change func(cfg *ManagerConfig)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.config)
	cfg := m.config
	m.resetIdleTimerLocked()
	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: config updated",
			slog.Bool("keepAlive", cfg.KeepAlive),
			slog.Duration("idleTimeout", cfg.IdleTimeout),
		)
	}
}

// SetCustomInstructions caches the sanitized custom-instruction suffix that
// backends append to the system prompt on every inference. The caller must
// pass an already-sanitized string; the manager does NOT re-sanitize so the
// cached hash stays stable across sanitizer rule changes.
func (m *Manager) SetCustomInstructions(sanitized string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.customInstructions = sanitized
	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: custom instructions updated",
			slog.Int("length", len(sanitized)),
		)
	}
}

// CustomInstructions returns the currently cached suffix. Backends call this
// once per inference rather than reading from storage to keep the hot path
// off the SQLite mutex.
func (m *Manager) CustomInstructions() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.customInstructions
}

// EnsureRunning guarantees the provider is running. It is safe to call
// concurrently and repeatedly: a start or restart in progress is waited for.
func (m *Manager) EnsureRunning(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("vlm: manager: %w", err)
		}
		switch {
		case m.closed:
			return fmt.Errorf("%w: the app is closing", ErrEngineUnavailable)
		case m.isUpLocked():
			m.resetIdleTimerLocked()
			return nil
		case m.state == StateShuttingDown:
			return errors.New("vlm: manager: cannot start while shutting down")
		case m.starting == nil:
			// StateOff or StateError. This begins a new series of restarts.
			m.restartCount, m.crashesInRow = 0, 0
			attempt := m.beginStartLocked(ctx)
			return m.finishStartLocked(attempt, m.startLocked(attempt))
		}

		attempt := m.starting
		if logger.Log != nil {
			logger.Log.Debug("vlm: manager: waiting for the engine", slog.String("state", m.state.String()))
		}
		m.mu.Unlock()
		select {
		case <-attempt.done:
		case <-ctx.Done():
		}
		m.mu.Lock()
		// Any other error means that the caller that started it gave up or ran out
		// of time. This one still needs the engine.
		if ctx.Err() == nil && (errors.Is(attempt.err, ErrEngineUnavailable) || errors.Is(attempt.err, ErrEngineStopped)) {
			return attempt.err
		}
	}
}

// isUpLocked reports whether the engine accepts requests. mu MUST be held.
func (m *Manager) isUpLocked() bool {
	return m.state == StateReady || m.state == StateBusy || m.state == StateIdle
}

// beginStartLocked registers a start or restart, which must end with
// finishStartLocked. mu MUST be held.
func (m *Manager) beginStartLocked(ctx context.Context) *startAttempt {
	attempt := &startAttempt{done: make(chan struct{})}
	attempt.ctx, attempt.cancel = context.WithCancel(ctx)
	m.starting = attempt
	return attempt
}

// finishStartLocked releases everyone who waits for the attempt. mu MUST be held.
func (m *Manager) finishStartLocked(attempt *startAttempt, err error) error {
	attempt.err = err
	attempt.cancel()
	m.starting = nil
	close(attempt.done)
	return err
}

// startLocked starts the provider. mu MUST be held on entry; it is released
// during the blocking provider.Start call and re-acquired on return.
func (m *Manager) startLocked(attempt *startAttempt) error {
	if m.provider == nil {
		return fmt.Errorf("%w: no provider set", ErrEngineUnavailable)
	}

	p := m.provider
	m.state = StateStarting
	m.emitLocked("state_change", "provider starting")

	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: calling provider.Start",
			slog.String("provider", p.Name()),
		)
	}

	// Release lock during blocking Start.
	m.mu.Unlock()
	err := p.Start(attempt.ctx)
	m.mu.Lock()

	if m.state != StateStarting {
		// Stop or ReplaceProvider took over. It may have stopped waiting for this
		// attempt, so an engine that started after all has to be stopped here.
		if err == nil {
			m.mu.Unlock()
			stopErr := stopProvider(context.Background(), p, nil)
			m.mu.Lock()
			if stopErr != nil && logger.Log != nil {
				logger.Log.Warn("vlm: manager: engine did not stop cleanly", slog.Any("error", stopErr))
			}
		}
		return fmt.Errorf("%w while it started: %w", ErrEngineStopped, context.Canceled)
	}
	if err != nil && attempt.ctx.Err() != nil {
		// The caller gave up, which says nothing about the engine.
		m.state = StateOff
		m.emitLocked("state_change", "start cancelled")
		return fmt.Errorf("vlm: manager: start: %w", attempt.ctx.Err())
	}
	if err != nil {
		m.state = StateError
		m.emitLocked("error", fmt.Sprintf("provider.Start failed: %v", err))
		if logger.Log != nil {
			logger.Log.Debug("vlm: manager: provider.Start failed", slog.Any("error", err))
		}
		return fmt.Errorf("%w: start: %w", ErrEngineUnavailable, err)
	}

	m.state = StateReady
	m.run++
	m.startedAt = time.Now()
	m.resetIdleTimerLocked()
	m.startHealthMonitorLocked()
	m.emitLocked("state_change", "provider ready")

	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: provider started",
			slog.String("provider", p.Name()),
		)
	}

	return nil
}

// Stop shuts the provider down gracefully. It is idempotent, ends a start in
// progress, and returns only when the engine is gone or ctx is done.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	return m.stopAndUnlock(ctx)
}

// Close stops the engine for good. Once it returns, no more events are sent, so
// the caller may close the event channel.
func (m *Manager) Close(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	err := m.stopAndUnlock(ctx)
	m.mu.Lock()
	m.events = nil
	m.mu.Unlock()
	return err
}

// stopIfIdle is Stop for the idle timer, which can fire just as a photo arrives.
func (m *Manager) stopIfIdle(timerID int) {
	m.mu.Lock()
	if m.idleTimerID != timerID || m.inFlight > 0 || !m.isUpLocked() {
		m.mu.Unlock()
		return
	}
	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: idle timeout reached, stopping")
	}
	_ = m.stopAndUnlock(context.Background())
}

// stopAndUnlock implements Stop. mu MUST be held on entry and is released.
func (m *Manager) stopAndUnlock(ctx context.Context) error {
	if m.state == StateOff {
		m.mu.Unlock()
		return nil
	}
	if m.state == StateShuttingDown {
		stopped := m.stopped
		m.mu.Unlock()
		if stopped == nil {
			return nil
		}
		select {
		case <-stopped:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	finish := m.beginStopLocked()
	m.emitLocked("state_change", "shutting down")
	p, attempt := m.provider, m.starting
	m.mu.Unlock()

	stopErr := stopProvider(ctx, p, attempt)

	m.mu.Lock()
	finish()
	m.emitLocked("state_change", "provider stopped")
	m.mu.Unlock()

	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: provider stopped", slog.Any("error", stopErr))
	}

	return stopErr
}

// beginStopLocked keeps the engine from being used or started until the returned
// function is called. mu MUST be held for both.
func (m *Manager) beginStopLocked() (finish func()) {
	m.state = StateShuttingDown
	stopped := make(chan struct{})
	m.stopped = stopped
	m.cancelIdleTimerLocked()
	m.cancelHealthMonitorLocked()
	if m.starting != nil {
		m.starting.cancel()
	}
	return func() {
		m.state = StateOff
		m.stopped = nil
		close(stopped)
	}
}

// stopProvider ends the engine process. A cancelled start is waited for first,
// because it could otherwise launch a process that nobody stops.
func stopProvider(ctx context.Context, p VLMProvider, attempt *startAttempt) error {
	stopCtx, cancel := context.WithTimeout(ctx, engineStopTimeout)
	defer cancel()
	if attempt != nil {
		select {
		case <-attempt.done:
		case <-stopCtx.Done():
			return fmt.Errorf("vlm: manager: engine start did not end: %w", stopCtx.Err())
		}
	}
	if p == nil {
		return nil
	}
	return p.Stop(stopCtx)
}

// ResetIdleTimer resets the idle timer from outside the manager (e.g. after
// inference). Safe to call without holding the lock.
func (m *Manager) ResetIdleTimer() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resetIdleTimerLocked()
}

// resetIdleTimerLocked resets the idle timer. mu MUST be held.
func (m *Manager) resetIdleTimerLocked() {
	m.cancelIdleTimerLocked()

	// Describing a photo can take longer than the timeout on a slow machine.
	if m.config.KeepAlive || m.config.IdleTimeout <= 0 || m.inFlight > 0 || !m.isUpLocked() {
		return
	}

	id := m.idleTimerID
	m.idleTimer = time.AfterFunc(m.config.IdleTimeout, func() { m.stopIfIdle(id) })
}

// cancelIdleTimerLocked cancels the idle timer if set. mu MUST be held.
func (m *Manager) cancelIdleTimerLocked() {
	m.idleTimerID++
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
}

// startHealthMonitorLocked launches the background health-check goroutine.
// mu MUST be held.
func (m *Manager) startHealthMonitorLocked() {
	m.cancelHealthMonitorLocked()

	ctx, cancel := context.WithCancel(context.Background())
	m.stopHealth = cancel

	go m.healthLoop(ctx, m.provider, m.run)

	if logger.Log != nil {
		logger.Log.Debug("vlm: manager: health monitor started")
	}
}

// cancelHealthMonitorLocked stops the health monitor goroutine. mu MUST be held.
func (m *Manager) cancelHealthMonitorLocked() {
	if m.stopHealth != nil {
		m.stopHealth()
		m.stopHealth = nil
	}
}

// healthLoop checks an engine run every 10 seconds and restarts the engine after
// 2 consecutive failures. It ends with the run it watches.
func (m *Manager) healthLoop(ctx context.Context, p VLMProvider, run int) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	failures := 0

	for {
		select {
		case <-ctx.Done():
			if logger.Log != nil {
				logger.Log.Debug("vlm: manager: health loop exiting")
			}
			return
		case <-ticker.C:
		}

		err := checkHealth(ctx, p)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failures = 0
			continue
		}
		failures++
		if logger.Log != nil {
			logger.Log.Debug("vlm: manager: health check failed",
				slog.Int("failures", failures),
				slog.Any("error", err),
			)
		}
		if failures >= 2 {
			// The next run has its own loop.
			if err := m.restart(run); err != nil && logger.Log != nil {
				logger.Log.Warn("vlm: manager: engine could not be restarted", slog.Any("error", err))
			}
			return
		}
	}
}

// checkHealth asks the engine whether it still works.
func checkHealth(ctx context.Context, p VLMProvider) error {
	healthCtx, cancel := context.WithTimeout(ctx, engineHealthTimeout)
	defer cancel()
	return p.Health(healthCtx)
}

// restart replaces an engine run that no longer works, after a wait that doubles
// each time. Once MaxRestarts is exceeded without an answer in between, it gives up
// with ErrEngineUnavailable.
// If the run is over already, it returns nil if somebody else took care of the engine,
// and an error if the engine was stopped, which a caller must not undo.
func (m *Manager) restart(run int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.state == StateOff || m.state == StateShuttingDown:
		return ErrEngineStopped
	case m.state == StateError:
		return fmt.Errorf("%w: it stopped working", ErrEngineUnavailable)
	case m.run != run || !m.isUpLocked():
		return nil
	}

	// Not the context of a caller: the engine is shared, and Stop cancels this.
	attempt := m.beginStartLocked(context.Background())
	m.state = StateCrashed
	m.lastCrash = time.Now()
	m.restartCount++
	m.crashesInRow++
	m.cancelIdleTimerLocked()
	m.cancelHealthMonitorLocked()
	m.emitLocked("crash", fmt.Sprintf("provider crashed (restart %d/%d)", m.crashesInRow, m.config.MaxRestarts))
	return m.finishStartLocked(attempt, m.restartLocked(attempt))
}

// restartLocked is the part of restart that releases mu while it waits.
func (m *Manager) restartLocked(attempt *startAttempt) error {
	crashes, maxRestarts, backoff := m.crashesInRow, m.config.MaxRestarts, m.config.RestartBackoff
	p := m.provider
	m.mu.Unlock()

	if logger.Log != nil {
		logger.Log.Warn("vlm: manager: engine stopped working",
			slog.Int("crashesInRow", crashes),
			slog.Int("maxRestarts", maxRestarts),
		)
	}
	// The process may still exist without answering, holding gigabytes of memory.
	if err := stopProvider(attempt.ctx, p, nil); err != nil && logger.Log != nil {
		logger.Log.Warn("vlm: manager: crashed engine did not stop cleanly", slog.Any("error", err))
	}
	if crashes <= maxRestarts {
		// Exponential backoff: 2s, 4s, 8s, …
		for range crashes - 1 {
			backoff *= 2
		}
		select {
		case <-attempt.ctx.Done():
		case <-time.After(backoff):
		}
	}

	m.mu.Lock()
	if m.state != StateCrashed {
		return fmt.Errorf("%w while it restarted: %w", ErrEngineStopped, context.Canceled)
	}
	if crashes > maxRestarts {
		m.state = StateError
		m.emitLocked("error", "max restarts exceeded")
		return fmt.Errorf("%w: it stopped working %d times", ErrEngineUnavailable, crashes)
	}
	return m.startLocked(attempt)
}

// emitLocked sends a ManagerEvent to the events channel without blocking.
// mu MUST be held.
func (m *Manager) emitLocked(eventType, message string) {
	if m.events == nil {
		return
	}
	evt := ManagerEvent{
		Type:      eventType,
		State:     m.state.String(),
		Message:   message,
		Timestamp: time.Now(),
	}
	if m.provider != nil {
		info := m.provider.ModelInfo()
		evt.ModelName, evt.Backend = info.Name, info.Backend
	}
	select {
	case m.events <- evt:
	default:
		// Channel full — drop the event to avoid blocking.
	}
}

// Status returns a point-in-time snapshot of the manager.
func (m *Manager) Status() ManagerStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	var uptime string
	if !m.startedAt.IsZero() && (m.state == StateReady || m.state == StateBusy || m.state == StateIdle) {
		uptime = time.Since(m.startedAt).Truncate(time.Second).String()
	}

	status := ManagerStatus{
		State:        m.state.String(),
		RestartCount: m.restartCount,
		InferCount:   m.inferCount,
		Uptime:       uptime,
	}

	if m.provider != nil {
		info := m.provider.ModelInfo()
		status.ModelName = info.Name
		status.Backend = info.Backend
		// The provider outlives its process, so only a running engine holds memory.
		if m.isUpLocked() {
			status.RAMUsageMB = info.RAMUsage / (1024 * 1024)
		}
	}

	return status
}

// ScorePhoto ensures the provider is running and delegates to provider.ScorePhoto.
// The cached custom-instruction suffix is stamped onto the request so backends
// don't need access to app config.
func (m *Manager) ScorePhoto(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error) {
	return infer(ctx, m, func(p VLMProvider, instructions string) (*describe.VLMScore, error) {
		if req.CustomInstructions == "" {
			req.CustomInstructions = instructions
		}
		return p.ScorePhoto(ctx, req)
	})
}

// RankPhotos ensures the provider is running and delegates to provider.RankPhotos.
// The cached custom-instruction suffix is stamped onto the request so backends
// don't need access to app config.
func (m *Manager) RankPhotos(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
	return infer(ctx, m, func(p VLMProvider, instructions string) (*describe.RankingResult, error) {
		if req.CustomInstructions == "" {
			req.CustomInstructions = instructions
		}
		return p.RankPhotos(ctx, req)
	})
}

// infer runs one request on a running engine. If the engine died, it is restarted and
// the request repeated once: the engine may have ended for another reason, such as a
// lack of memory. A second crash suggests that the request itself is the cause.
func infer[T any](ctx context.Context, m *Manager, request func(p VLMProvider, instructions string) (*T, error)) (*T, error) {
	result, restarted, err := inferOnce(ctx, m, request)
	if err != nil && restarted {
		if logger.Log != nil {
			logger.Log.Info("vlm: manager: repeating the request on the new engine", slog.Any("error", err))
		}
		result, _, err = inferOnce(ctx, m, request)
	}
	return result, err
}

// inferOnce reports restarted if the engine died and a new one is running.
func inferOnce[T any](ctx context.Context, m *Manager, request func(p VLMProvider, instructions string) (*T, error)) (result *T, restarted bool, err error) {
	if err := m.EnsureRunning(ctx); err != nil {
		return nil, false, err
	}

	m.mu.Lock()
	if !m.isUpLocked() {
		m.mu.Unlock()
		return nil, false, ErrEngineStopped
	}
	p, run, instructions := m.provider, m.run, m.customInstructions
	m.inFlight++
	m.cancelIdleTimerLocked()
	m.mu.Unlock()

	result, err = request(p, instructions)

	m.mu.Lock()
	m.inFlight--
	m.lastInfer = time.Now()
	if err == nil {
		m.inferCount++
		m.crashesInRow = 0
	}
	m.resetIdleTimerLocked()
	m.mu.Unlock()

	if err == nil || ctx.Err() != nil {
		return result, false, err
	}
	if healthErr := checkHealth(ctx, p); healthErr == nil || ctx.Err() != nil {
		return result, false, err
	}
	// Loading the model takes long, so a cancelled caller does not wait for it.
	done := make(chan error, 1)
	go func() { done <- m.restart(run) }()
	select {
	case restartErr := <-done:
		if errors.Is(restartErr, ErrEngineUnavailable) || errors.Is(restartErr, ErrEngineStopped) {
			return nil, false, fmt.Errorf("%w: %w", restartErr, err)
		}
		return result, restartErr == nil, err
	case <-ctx.Done():
	}
	return result, false, err
}

// ProviderModelInfo returns the ModelInfo of the current provider, or an empty
// ModelInfo if no provider is set.
func (m *Manager) ProviderModelInfo() describe.ModelInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.provider == nil {
		return describe.ModelInfo{}
	}
	return m.provider.ModelInfo()
}
