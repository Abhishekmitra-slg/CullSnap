package vlm

import (
	"cullsnap/internal/describe"
	"testing"
)

func TestHardwareTierString(t *testing.T) {
	tests := []struct {
		tier HardwareTier
		want string
	}{
		{TierLegacy, "legacy"},
		{TierBasic, "basic"},
		{TierCapable, "capable"},
		{TierPower, "power"},
	}
	for _, tt := range tests {
		if got := tt.tier.String(); got != tt.want {
			t.Errorf("HardwareTier(%d).String() = %q, want %q", tt.tier, got, tt.want)
		}
	}
}

func TestScoreRequestDefaults(t *testing.T) {
	req := describe.ScoreRequest{PhotoPath: "/tmp/test.jpg"}
	if req.TokenBudget != 0 {
		t.Error("expected zero token budget before setting")
	}
}

func TestVLMScoreValidateIssuesLimit(t *testing.T) {
	score := describe.VLMScore{
		Aesthetic:     0.5,
		Composition:   0.5,
		Expression:    0.5,
		TechnicalQual: 0.5,
		SceneType:     "portrait",
		Explanation:   "test",
		Issues:        []string{"a", "b", "c", "d"},
	}
	if err := score.Validate(); err == nil {
		t.Error("expected error for >3 issues")
	}
}
