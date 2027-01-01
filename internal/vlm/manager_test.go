package vlm

import (
	"context"
	"cullsnap/internal/describe"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// mockProvider is a test double for VLMProvider.
type mockProvider struct {
	mu          sync.Mutex
	startErr    error
	stopErr     error
	healthErr   error
	started     bool
	stopped     bool
	healthCalls int
	scoreResult *describe.VLMScore
	scoreErr    error
}

func (p *mockProvider) Name() string { return "mock" }

func (p *mockProvider) Start(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.startErr != nil {
		return p.startErr
	}
	p.started = true
	return nil
}

func (p *mockProvider) Stop(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	if p.stopErr != nil {
		return p.stopErr
	}
	return nil
}

func (p *mockProvider) Health(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.healthCalls++
	return p.healthErr
}

func (p *mockProvider) ScorePhoto(_ context.Context, _ describe.ScoreRequest) (*describe.VLMScore, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.scoreResult, p.scoreErr
}

func (p *mockProvider) RankPhotos(_ context.Context, _ describe.RankRequest) (*describe.RankingResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return &describe.RankingResult{Explanation: "mock ranking"}, nil
}

func (p *mockProvider) ModelInfo() describe.ModelInfo {
	return describe.ModelInfo{Name: "mock-model", Backend: "mock"}
}

// TestManagerInitialState verifies that a newly created manager starts in StateOff.
func TestManagerInitialState(t *testing.T) {
	cfg := DefaultManagerConfig()
	m := NewManager(cfg, nil)
	if got := m.State(); got != StateOff {
		t.Errorf("initial state = %v, want StateOff", got)
	}
}

// TestManagerStartStop verifies EnsureRunning transitions to StateReady and
// Stop transitions back to StateOff.
func TestManagerStartStop(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true // prevent idle timer from interfering

	events := make(chan ManagerEvent, 16)
	m := NewManager(cfg, events)

	mp := &mockProvider{}
	m.SetProvider(mp)

	ctx := context.Background()

	if err := m.EnsureRunning(ctx); err != nil {
		t.Fatalf("EnsureRunning error: %v", err)
	}

	if got := m.State(); got != StateReady {
		t.Errorf("after EnsureRunning state = %v, want StateReady", got)
	}

	mp.mu.Lock()
	started := mp.started
	mp.mu.Unlock()

	if !started {
		t.Error("expected provider.started = true after EnsureRunning")
	}

	if err := m.Stop(ctx); err != nil {
		t.Fatalf("Stop error: %v", err)
	}

	if got := m.State(); got != StateOff {
		t.Errorf("after Stop state = %v, want StateOff", got)
	}
}

// TestManagerIdleTimeout verifies that the manager stops after IdleTimeout
// when KeepAlive is false.
func TestManagerIdleTimeout(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = false
	cfg.IdleTimeout = 50 * time.Millisecond

	m := NewManager(cfg, nil)
	mp := &mockProvider{}
	m.SetProvider(mp)

	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning error: %v", err)
	}

	// Wait long enough for the idle timer to fire.
	time.Sleep(200 * time.Millisecond)

	if got := m.State(); got != StateOff {
		t.Errorf("after idle timeout state = %v, want StateOff", got)
	}
}

// TestManagerKeepAliveIgnoresIdleTimeout verifies that when KeepAlive is true
// the idle timeout does NOT stop the manager.
func TestManagerKeepAliveIgnoresIdleTimeout(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true
	cfg.IdleTimeout = 50 * time.Millisecond

	m := NewManager(cfg, nil)
	mp := &mockProvider{}
	m.SetProvider(mp)

	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning error: %v", err)
	}

	// Wait past what would be the idle timeout.
	time.Sleep(200 * time.Millisecond)

	if got := m.State(); got == StateOff {
		t.Errorf("with KeepAlive=true manager stopped after idle timeout — should stay running")
	}

	_ = m.Stop(context.Background())
}

// TestManagerEnsureRunningIdempotent verifies that calling EnsureRunning
// multiple times on an already-running manager is a no-op.
func TestManagerEnsureRunningIdempotent(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true

	m := NewManager(cfg, nil)
	mp := &mockProvider{}
	m.SetProvider(mp)

	ctx := context.Background()

	for i := range 3 {
		if err := m.EnsureRunning(ctx); err != nil {
			t.Fatalf("EnsureRunning call %d error: %v", i+1, err)
		}
	}

	if got := m.State(); got != StateReady {
		t.Errorf("after 3x EnsureRunning state = %v, want StateReady", got)
	}

	_ = m.Stop(ctx)
}

// TestManagerConfigUpdate verifies Config returns current config and UpdateConfig changes it.
func TestManagerConfigUpdate(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = false
	cfg.IdleTimeout = 10 * time.Second

	m := NewManager(cfg, nil)
	got := m.Config()
	if got.KeepAlive != false || got.IdleTimeout != 10*time.Second {
		t.Errorf("Config() = %+v, want KeepAlive=false IdleTimeout=10s", got)
	}

	m.UpdateConfig(func(c *ManagerConfig) { c.KeepAlive, c.IdleTimeout = true, 5*time.Minute })
	if got := m.Config(); got.KeepAlive != true || got.IdleTimeout != 5*time.Minute {
		t.Errorf("after UpdateConfig: Config() = %+v, want KeepAlive=true IdleTimeout=5m", got)
	}
}

// TestManagerStatusOff verifies Status on an un-started manager returns StateOff info.
func TestManagerStatusOff(t *testing.T) {
	m := NewManager(DefaultManagerConfig(), nil)
	s := m.Status()
	if s.State != StateOff.String() {
		t.Errorf("Status().State = %q, want %q", s.State, StateOff.String())
	}
	if s.Uptime != "" {
		t.Errorf("Status().Uptime = %q, want empty", s.Uptime)
	}
}

// TestManagerStatusRunning verifies Status reports model info when provider is set and running.
func TestManagerStatusRunning(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true
	m := NewManager(cfg, nil)
	m.SetProvider(&mockProvider{})

	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	defer m.Stop(context.Background())

	s := m.Status()
	if s.State != StateReady.String() {
		t.Errorf("Status().State = %q, want %q", s.State, StateReady.String())
	}
	if s.ModelName != "mock-model" || s.Backend != "mock" {
		t.Errorf("Status() model = %q/%q, want mock-model/mock", s.ModelName, s.Backend)
	}
}

// TestManagerProviderModelInfoNil verifies ProviderModelInfo returns empty info with no provider.
func TestManagerProviderModelInfoNil(t *testing.T) {
	m := NewManager(DefaultManagerConfig(), nil)
	info := m.ProviderModelInfo()
	if info.Name != "" || info.Backend != "" {
		t.Errorf("ProviderModelInfo() with no provider = %+v, want empty", info)
	}
}

// TestManagerProviderModelInfoSet verifies ProviderModelInfo delegates to the set provider.
func TestManagerProviderModelInfoSet(t *testing.T) {
	m := NewManager(DefaultManagerConfig(), nil)
	m.SetProvider(&mockProvider{})
	info := m.ProviderModelInfo()
	if info.Name != "mock-model" || info.Backend != "mock" {
		t.Errorf("ProviderModelInfo() = %+v, want mock-model/mock", info)
	}
}

// TestManagerResetIdleTimer verifies ResetIdleTimer is safe to call even when no timer is set.
func TestManagerResetIdleTimer(t *testing.T) {
	m := NewManager(DefaultManagerConfig(), nil)
	// Should be safe to call before any timer is set — exercises the cancelLocked no-op branch.
	m.ResetIdleTimer()

	// Reset while running exercises the AfterFunc branch.
	cfg := DefaultManagerConfig()
	cfg.IdleTimeout = 10 * time.Minute
	m2 := NewManager(cfg, nil)
	m2.SetProvider(&mockProvider{})
	if err := m2.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	defer m2.Stop(context.Background())
	m2.ResetIdleTimer()
}

// TestManager_EngineFailureIsDistinguishable guards the batch loops in
// internal/app: they stop when the engine cannot start (each attempt may block
// for minutes) but carry on after a failure on a single photo.
func TestManager_EngineFailureIsDistinguishable(t *testing.T) {
	startErr := errors.New("binary missing")
	photoErr := errors.New("bad photo")

	tests := []struct {
		name            string
		provider        *mockProvider // nil means no model configured
		wantUnavailable bool
		wantCause       error
	}{
		{"no provider", nil, true, nil},
		{"start fails", &mockProvider{startErr: startErr}, true, startErr},
		{"photo fails", &mockProvider{scoreErr: photoErr}, false, photoErr},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := NewManager(DefaultManagerConfig(), nil)
			if tc.provider != nil {
				m.SetProvider(tc.provider)
			}
			if got, want := m.HasProvider(), tc.provider != nil; got != want {
				t.Errorf("HasProvider() = %v, want %v", got, want)
			}
			defer m.Stop(context.Background()) //nolint:errcheck // test cleanup

			_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "x.jpg"})
			if err == nil {
				t.Fatal("ScorePhoto() = nil error, want failure")
			}
			if got := errors.Is(err, ErrEngineUnavailable); got != tc.wantUnavailable {
				t.Errorf("errors.Is(ErrEngineUnavailable) = %v, want %v (err: %v)", got, tc.wantUnavailable, err)
			}
			if tc.wantCause != nil && !errors.Is(err, tc.wantCause) {
				t.Errorf("error %v does not wrap cause %v", err, tc.wantCause)
			}

			if tc.wantUnavailable {
				if _, err := m.RankPhotos(context.Background(), describe.RankRequest{}); !errors.Is(err, ErrEngineUnavailable) {
					t.Errorf("RankPhotos() = %v, want ErrEngineUnavailable", err)
				}
			}
		})
	}
}

// TestManager_ShuttingDownIsNotUnavailable keeps a transient idle shutdown from
// cancelling the rest of a batch.
func TestManager_ShuttingDownIsNotUnavailable(t *testing.T) {
	m := NewManager(DefaultManagerConfig(), nil)
	m.SetProvider(&mockProvider{})
	m.state = StateShuttingDown

	_, err := m.ScorePhoto(context.Background(), describe.ScoreRequest{PhotoPath: "x.jpg"})
	if err == nil || errors.Is(err, ErrEngineUnavailable) {
		t.Errorf("ScorePhoto() = %v, want an error other than ErrEngineUnavailable", err)
	}
}

// TestManagerReplaceProvider verifies that switching or removing a model never
// leaves the previous engine running unattended.
func TestManagerReplaceProvider(t *testing.T) {
	oldEngine, newEngine := &mockProvider{}, &mockProvider{}
	m := NewManager(DefaultManagerConfig(), nil)
	m.SetProvider(oldEngine)
	if err := m.EnsureRunning(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := m.ReplaceProvider(t.Context(), newEngine); err != nil {
		t.Fatal(err)
	}
	if !oldEngine.stopped {
		t.Error("previous engine was left running")
	}
	if got := m.State(); got != StateOff {
		t.Errorf("state = %v, want off", got)
	}
	if err := m.EnsureRunning(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !newEngine.started {
		t.Error("new engine was not used")
	}

	if err := m.ReplaceProvider(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if m.HasProvider() || !newEngine.stopped {
		t.Error("removing the model should stop its engine and clear it")
	}
	if err := m.EnsureRunning(t.Context()); !errors.Is(err, ErrEngineUnavailable) {
		t.Errorf("EnsureRunning without a model = %v, want ErrEngineUnavailable", err)
	}
}

func TestManagerReplaceProviderWhileBusy(t *testing.T) {
	for _, state := range []ManagerState{StateStarting, StateShuttingDown} {
		engine := &mockProvider{}
		m := NewManager(DefaultManagerConfig(), nil)
		m.SetProvider(engine)
		m.state = state
		if err := m.ReplaceProvider(t.Context(), nil); err == nil {
			t.Errorf("%v: expected an error", state)
		}
		if !m.HasProvider() || engine.stopped || m.State() != state {
			t.Errorf("%v: a refused switch must not change anything", state)
		}
	}
}

// An engine that is off holds no memory, although its provider still knows the model.
func TestManagerStatusReportsMemoryOnlyWhileRunning(t *testing.T) {
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true
	m := NewManager(cfg, nil)
	m.SetProvider(&sizedProvider{})

	if got := m.Status().RAMUsageMB; got != 0 {
		t.Errorf("before the start: RAMUsageMB = %d, want 0", got)
	}
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if got := m.Status().RAMUsageMB; got != 3 {
		t.Errorf("running: RAMUsageMB = %d, want 3", got)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if got := m.Status().RAMUsageMB; got != 0 {
		t.Errorf("after Stop: RAMUsageMB = %d, want 0", got)
	}
}

type sizedProvider struct{ mockProvider }

func (p *sizedProvider) ModelInfo() describe.ModelInfo {
	return describe.ModelInfo{Name: "mock-model", RAMUsage: 3 << 20}
}

// The window shows the model from these events alone once a run has begun.
func TestManagerEventsNameTheModel(t *testing.T) {
	events := make(chan ManagerEvent, 16)
	cfg := DefaultManagerConfig()
	cfg.KeepAlive = true
	m := NewManager(cfg, events)
	m.SetProvider(&sizedProvider{})

	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if len(events) == 0 {
		t.Fatal("no events")
	}
	for len(events) > 0 {
		evt := <-events
		encoded, err := json.Marshal(evt)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		if !strings.Contains(string(encoded), `"modelName":"mock-model"`) {
			t.Errorf("%s event %s does not name the model", evt.State, encoded)
		}
	}
}
