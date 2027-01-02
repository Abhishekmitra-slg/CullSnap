package analysis

import (
	"context"
	"cullsnap/internal/describe"
	"cullsnap/internal/logger"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
)

// TestNoteVLMSetupIssue verifies that only damaged files ask for a new setup, and
// not an engine that is short of memory, for example.
func TestNoteVLMSetupIssue(t *testing.T) {
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &Engine{}
	a.NoteSetupIssue(fmt.Errorf("%w: start: %w", vlm.ErrEngineUnavailable, errors.New("out of memory")))
	if issue := a.SetupIssue(); issue != "" {
		t.Errorf("issue after an engine failure = %q, want none", issue)
	}
	a.NoteSetupIssue(fmt.Errorf("%w: start: %w", vlm.ErrEngineUnavailable, vlm.ErrSetupIncomplete))
	if issue := a.SetupIssue(); issue != vlmSetupIssueMessage {
		t.Errorf("issue after a file check failed = %q", issue)
	}
}

// damagedEngine is an engine whose files do not pass their check until it is repaired.
type damagedEngine struct {
	vlm.VLMProvider
	repaired bool
}

func (e *damagedEngine) Start(context.Context) error {
	if e.repaired {
		return nil
	}
	return fmt.Errorf("%w: SHA-256 is abc, want def", vlm.ErrSetupIncomplete)
}
func (e *damagedEngine) Name() string                  { return "damaged" }
func (e *damagedEngine) Stop(context.Context) error    { return nil }
func (e *damagedEngine) Health(context.Context) error  { return nil }
func (e *damagedEngine) ModelInfo() describe.ModelInfo { return describe.ModelInfo{Name: "damaged"} }

// TestDamagedModelIsCheckedOnce verifies that an analysis does not read a damaged
// model of several gigabytes again, that Settings says what to do about it, and that
// a start there can end the problem.
func TestDamagedModelIsCheckedOnce(t *testing.T) {
	a, _ := newTestEngine(t)
	engine := &damagedEngine{}
	a.manager = vlm.NewManager(vlm.DefaultManagerConfig(), nil)
	a.manager.SetProvider(engine)
	if !a.CanDescribe() {
		t.Error("the model is not used before its check")
	}

	if err := a.StartEngine(t.Context()); !errors.Is(err, errVLMSetupNeeded) {
		t.Errorf("StartEngine = %v, want the message about the setup", err)
	}
	if a.SetupIssue() == "" || a.CanDescribe() {
		t.Error("the next analysis would check the damaged model again")
	}

	engine.repaired = true
	if err := a.StartEngine(t.Context()); err != nil {
		t.Errorf("StartEngine after the repair = %v", err)
	}
	if a.SetupIssue() != "" || !a.CanDescribe() {
		t.Error("the model is not used after a start that worked")
	}
}
