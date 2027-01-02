package describe

import "testing"

func TestVLMScoreValidate(t *testing.T) {
	valid := VLMScore{
		Aesthetic:     0.8,
		Composition:   0.7,
		Expression:    0.6,
		TechnicalQual: 0.9,
		SceneType:     "portrait",
		Explanation:   "Sharp focus, nice composition",
		TokensUsed:    150,
	}
	if err := valid.Validate(); err != nil {
		t.Errorf("valid score got error: %v", err)
	}

	outOfRange := valid
	outOfRange.Aesthetic = 1.5
	if err := outOfRange.Validate(); err == nil {
		t.Error("expected error for aesthetic > 1.0")
	}

	noExplanation := valid
	noExplanation.Explanation = ""
	if err := noExplanation.Validate(); err == nil {
		t.Error("expected error for empty explanation")
	}
}
