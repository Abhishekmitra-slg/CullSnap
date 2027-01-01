package vlm

import (
	"context"
	"cullsnap/internal/describe"
	"errors"
	"sync"
	"testing"
	"time"
)

// engineProvider behaves like a real engine: it has one process at a time, and
// starting it can take long.
type engineProvider struct {
	mockProvider
	mu         sync.Mutex
	running    int           // processes alive
	maxRunning int           // most processes alive at once
	starts     int           // successful starts
	startGate  chan struct{} // Start blocks until closed or cancelled, if not nil
	inferGate  chan struct{} // ScorePhoto blocks until closed, if not nil
	dead       bool          // the process is gone, until the next start
	dieOn      string        // the process ends while handling this photo
	dieOnce    bool          // dieOn only happens the first time
}

func (p *engineProvider) Start(ctx context.Context) error {
	p.mu.Lock()
	gate := p.startGate
	p.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.starts++
	p.running++
	p.maxRunning = max(p.maxRunning, p.running)
	p.dead = false
	return nil
}

func (p *engineProvider) Stop(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = 0
	return nil
}

func (p *engineProvider) Health(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dead || p.running == 0 {
		return errors.New("connection refused")
	}
	return nil
}

func (p *engineProvider) ScorePhoto(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error) {
	p.mu.Lock()
	gate := p.inferGate
	if req.PhotoPath == p.dieOn {
		p.dead = true
		if p.dieOnce {
			p.dieOn = ""
		}
	}
	broken := p.dead || p.running == 0
	p.mu.Unlock()
	if broken {
		return nil, errors.New("connection refused")
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if err := p.Health(ctx); err != nil {
			return nil, err
		}
	}
	return &describe.VLMScore{Explanation: "ok"}, nil
}

func (p *engineProvider) counts() (running, maxRunning, starts int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running, p.maxRunning, p.starts
}

func testManager(t *testing.T, p VLMProvider, change func(*ManagerConfig)) *Manager {
	t.Helper()
	cfg := DefaultManagerConfig()
	cfg.RestartBackoff = time.Millisecond
	if change != nil {
		change(&cfg)
	}
	m := NewManager(cfg, make(chan ManagerEvent, 32))
	m.SetProvider(p)
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	return m
}

func waitForState(t *testing.T, m *Manager, want ManagerState) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if m.State() == want {
			return
		}
	}
	t.Fatalf("state = %v, want %v", m.State(), want)
}

// within fails the test if fn takes longer than anyone would wait.
func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s hangs", what)
	}
}

// A slow photo must not have its engine stopped by the idle timer.
func TestManagerIdleTimerWaitsForInference(t *testing.T) {
	p := &engineProvider{inferGate: make(chan struct{})}
	m := testManager(t, p, func(c *ManagerConfig) { c.IdleTimeout = 20 * time.Millisecond })

	result := make(chan error, 1)
	go func() {
		_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "a"})
		result <- err
	}()
	time.Sleep(150 * time.Millisecond)
	close(p.inferGate)
	if err := <-result; err != nil {
		t.Errorf("photo failed: %v", err)
	}
	waitForState(t, m, StateOff) // the timer still works afterwards
}

// A second caller has to wait for the engine, not fail because it is not up yet.
func TestManagerSecondCallerWaitsForStart(t *testing.T) {
	p := &engineProvider{startGate: make(chan struct{})}
	m := testManager(t, p, nil)

	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "a"})
			results <- err
		}()
	}
	waitForState(t, m, StateStarting)
	time.Sleep(50 * time.Millisecond)
	close(p.startGate)
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("photo failed: %v", err)
		}
	}
}

// Quitting while the engine loads must neither wait for minutes nor leave it running.
func TestManagerStopDuringStart(t *testing.T) {
	p := &engineProvider{startGate: make(chan struct{})}
	m := testManager(t, p, nil)

	started := make(chan error, 1)
	go func() { started <- m.EnsureRunning(context.Background()) }()
	waitForState(t, m, StateStarting)

	within(t, "Stop", func() { _ = m.Stop(context.Background()) })
	within(t, "EnsureRunning", func() {
		if err := <-started; err == nil {
			t.Error("EnsureRunning reported a running engine after Stop")
		}
	})
	if got := m.State(); got != StateOff {
		t.Errorf("state = %v, want off", got)
	}
	if running, _, _ := p.counts(); running != 0 {
		t.Error("the engine was left running")
	}
}

// Cancelling the analysis that started the engine is not an engine failure.
func TestManagerCancelDuringStart(t *testing.T) {
	p := &engineProvider{startGate: make(chan struct{})}
	m := testManager(t, p, nil)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan error, 1)
	go func() { started <- m.EnsureRunning(ctx) }()
	waitForState(t, m, StateStarting)

	// Another analysis is already waiting for the same engine.
	second := make(chan error, 1)
	go func() { second <- m.EnsureRunning(context.Background()) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	within(t, "EnsureRunning", func() {
		if err := <-started; !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
	})
	close(p.startGate)
	within(t, "second EnsureRunning", func() {
		if err := <-second; err != nil {
			t.Errorf("second caller failed: %v", err)
		}
	})
}

// The time limit of one analysis must not fail another one.
func TestManagerTimeoutDuringStart(t *testing.T) {
	p := &engineProvider{startGate: make(chan struct{})}
	m := testManager(t, p, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- m.EnsureRunning(ctx) }()
	waitForState(t, m, StateStarting)

	second := make(chan error, 1)
	go func() { second <- m.EnsureRunning(context.Background()) }()
	within(t, "EnsureRunning", func() {
		if err := <-started; !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want context.DeadlineExceeded", err)
		}
	})
	close(p.startGate)
	within(t, "second EnsureRunning", func() {
		if err := <-second; err != nil {
			t.Errorf("second caller failed: %v", err)
		}
	})
}

// stubbornProvider finishes its start although it was cancelled.
type stubbornProvider struct{ engineProvider }

func (p *stubbornProvider) Start(context.Context) error {
	return p.engineProvider.Start(context.Background())
}

// A Stop that ran out of time must not leave behind an engine that starts later.
func TestManagerStopTimeoutDuringStart(t *testing.T) {
	p := &stubbornProvider{engineProvider{startGate: make(chan struct{})}}
	m := testManager(t, p, nil)
	started := make(chan error, 1)
	go func() { started <- m.EnsureRunning(context.Background()) }()
	waitForState(t, m, StateStarting)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := m.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Stop error = %v, want context.DeadlineExceeded", err)
	}
	close(p.startGate)
	within(t, "EnsureRunning", func() {
		if err := <-started; err == nil {
			t.Error("EnsureRunning reported a running engine after Stop")
		}
	})
	if running, _, starts := p.counts(); running != 0 || starts != 1 {
		t.Errorf("running = %d, starts = %d, want the started engine to be stopped", running, starts)
	}
}

// A crash costs the photo that caused it, not all the photos after it, and the
// old process must be gone before a new one starts.
func TestManagerRecoversFromCrash(t *testing.T) {
	p := &engineProvider{dieOn: "bad"}
	m := testManager(t, p, nil)

	failed := 0
	for _, photo := range []string{"a", "bad", "b", "c"} {
		if _, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: photo}); err != nil {
			failed++
			if photo != "bad" || errors.Is(err, ErrEngineUnavailable) {
				t.Errorf("%s: %v", photo, err)
			}
		}
	}
	if failed != 1 {
		t.Errorf("%d photos failed, want 1", failed)
	}
	if _, maxRunning, starts := p.counts(); maxRunning != 1 || starts != 3 {
		t.Errorf("up to %d engines at once and %d starts, want 1 and 3", maxRunning, starts)
	}
}

// An engine that was killed from outside costs no photo at all.
func TestManagerRepeatsPhotoAfterCrash(t *testing.T) {
	p := &engineProvider{dieOn: "a", dieOnce: true}
	m := testManager(t, p, nil)
	if _, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "a"}); err != nil {
		t.Errorf("the photo was lost: %v", err)
	}
	if running, _, starts := p.counts(); running != 1 || starts != 2 {
		t.Errorf("%d engines running after %d starts, want 1 after 2", running, starts)
	}
}

// Crashes with answers in between are single bad photos, not a broken engine.
func TestManagerKeepsGoingBetweenBadPhotos(t *testing.T) {
	p := &engineProvider{dieOn: "bad"}
	m := testManager(t, p, func(c *ManagerConfig) { c.MaxRestarts = 2 })
	for range 4 {
		if _, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "bad"}); err == nil || errors.Is(err, ErrEngineUnavailable) {
			t.Fatalf("bad photo: error = %v, want a failure of this photo only", err)
		}
		if _, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "good"}); err != nil {
			t.Fatalf("good photo: %v", err)
		}
	}
}

// An engine that always crashes must end the batch instead of restarting forever.
func TestManagerGivesUpOnCrashingEngine(t *testing.T) {
	p := &engineProvider{dieOn: "bad"}
	m := testManager(t, p, func(c *ManagerConfig) { c.MaxRestarts = 2 })
	var err error
	for range 2 {
		_, err = m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "bad"})
	}
	if !errors.Is(err, ErrEngineUnavailable) {
		t.Errorf("error = %v, want ErrEngineUnavailable", err)
	}
	if running, _, starts := p.counts(); running != 0 || starts != 3 {
		t.Errorf("%d engines running after %d starts, want 0 after 3", running, starts)
	}
	if got := m.State(); got != StateError {
		t.Errorf("state = %v, want error", got)
	}
}

func TestManagerStopDuringRestart(t *testing.T) {
	p := &engineProvider{dieOn: "bad"}
	m := testManager(t, p, func(c *ManagerConfig) { c.RestartBackoff = time.Hour })
	scored := make(chan error, 1)
	go func() {
		_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "bad"})
		scored <- err
	}()
	waitForState(t, m, StateCrashed)
	within(t, "Stop", func() { _ = m.Stop(context.Background()) })
	within(t, "ScorePhoto", func() { <-scored })
	if running, _, _ := p.counts(); running != 0 || m.State() != StateOff {
		t.Errorf("%d engines running in state %v, want none and off", running, m.State())
	}
}

// Stopping the engine in Settings must not be undone by a photo that failed because of it.
func TestManagerStopDuringPhoto(t *testing.T) {
	p := &engineProvider{inferGate: make(chan struct{})}
	m := testManager(t, p, nil)
	scored := make(chan error, 1)
	go func() {
		_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "a"})
		scored <- err
	}()
	waitForState(t, m, StateReady)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		m.mu.Lock()
		reading := m.inFlight > 0
		m.mu.Unlock()
		if reading {
			break
		}
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(p.inferGate)
	within(t, "ScorePhoto", func() {
		if err := <-scored; err == nil {
			t.Error("the photo was scored by a stopped engine")
		}
	})
	if _, _, starts := p.counts(); starts != 1 || m.State() != StateOff {
		t.Errorf("starts = %d in state %v, want 1 and off", starts, m.State())
	}
}

// After Close the owner closes the event channel, so nothing may be sent any
// more, and work that is still winding down must not start the engine again.
func TestManagerClose(t *testing.T) {
	events := make(chan ManagerEvent, 1)
	m := NewManager(DefaultManagerConfig(), events)
	p := &engineProvider{}
	m.SetProvider(p)
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(events)
	if err := m.EnsureRunning(context.Background()); !errors.Is(err, ErrEngineUnavailable) {
		t.Errorf("EnsureRunning after Close = %v, want ErrEngineUnavailable", err)
	}
	if err := m.ReplaceProvider(context.Background(), nil); err != nil {
		t.Error(err)
	}
	if running, _, _ := p.counts(); running != 0 {
		t.Error("the engine was left running")
	}
}

// Stop must not return before the engine is gone, also if something else is
// already stopping it: the app exits right after.
func TestManagerStopWaitsForOtherStop(t *testing.T) {
	p := &slowStopProvider{release: make(chan struct{}), stopping: make(chan struct{})}
	m := testManager(t, p, nil)
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatal(err)
	}
	go func() { _ = m.Stop(context.Background()) }()
	<-p.stopping
	second := make(chan struct{})
	go func() { defer close(second); _ = m.Stop(context.Background()) }()
	select {
	case <-second:
		t.Error("Stop returned while the engine was still stopping")
	case <-time.After(50 * time.Millisecond):
	}
	close(p.release)
	within(t, "Stop", func() { <-second })
}

type slowStopProvider struct {
	mockProvider
	once     sync.Once
	stopping chan struct{}
	release  chan struct{}
}

func (p *slowStopProvider) Stop(context.Context) error {
	p.once.Do(func() { close(p.stopping) })
	<-p.release
	return nil
}

// Cancelling the analysis must work at once, also while a crashed engine reloads.
func TestManagerCancelDuringRestart(t *testing.T) {
	p := &engineProvider{dieOn: "bad"}
	m := testManager(t, p, func(c *ManagerConfig) { c.RestartBackoff = time.Hour })
	ctx, cancel := context.WithCancel(context.Background())
	scored := make(chan error, 1)
	go func() {
		_, err := m.ScorePhoto(ctx, describe.ScoreRequest{PhotoPath: "bad"})
		scored <- err
	}()
	waitForState(t, m, StateCrashed)
	cancel()
	within(t, "ScorePhoto", func() { <-scored })
}

// TestManagerKeepAliveAppliesToRunningEngine verifies that the setting works on an engine
// that is already running: turned on, the pending stop is cancelled, and turned off, the
// engine stops after the timeout.
func TestManagerKeepAliveAppliesToRunningEngine(t *testing.T) {
	m := testManager(t, &mockProvider{}, func(c *ManagerConfig) { c.IdleTimeout = 100 * time.Millisecond })
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatal(err)
	}

	m.UpdateConfig(func(c *ManagerConfig) { c.KeepAlive = true })
	time.Sleep(300 * time.Millisecond)
	if got := m.State(); got != StateReady {
		t.Fatalf("state = %v while the engine must keep running", got)
	}

	m.UpdateConfig(func(c *ManagerConfig) { c.KeepAlive = false })
	deadline := time.Now().Add(5 * time.Second)
	for m.State() != StateOff {
		if time.Now().After(deadline) {
			t.Fatalf("state = %v, want the idle engine to stop", m.State())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
