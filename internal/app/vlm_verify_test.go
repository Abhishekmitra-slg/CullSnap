package app

import (
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	"testing"
)

// TestNoteVLMSetupIssue verifies that only damaged files ask for a new setup, and
// not an engine that is short of memory, for example.
func TestNoteVLMSetupIssue(t *testing.T) {
	a := &App{}
	a.noteVLMSetupIssue(fmt.Errorf("%w: start: %w", vlm.ErrEngineUnavailable, errors.New("out of memory")))
	if issue := a.vlmSetupIssue(); issue != "" {
		t.Errorf("issue after an engine failure = %q, want none", issue)
	}
	a.noteVLMSetupIssue(fmt.Errorf("%w: start: %w", vlm.ErrEngineUnavailable, vlm.ErrSetupIncomplete))
	if issue := a.vlmSetupIssue(); issue != vlmSetupIssueMessage {
		t.Errorf("issue after a file check failed = %q", issue)
	}
}
