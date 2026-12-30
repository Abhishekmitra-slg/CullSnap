package scoring

import (
	"math"
	"testing"
)

const floatTol = 1e-9

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

// TestDefaultWeights verifies that the default weights sum to exactly 1.0.
func TestDefaultWeights(t *testing.T) {
	w := DefaultWeights()
	sum := w.Aesthetic + w.Sharpness + w.Face + w.Composition
	if !approxEqual(sum, 1.0, floatTol) {
		t.Errorf("DefaultWeights sum = %v, want 1.0", sum)
	}
}

// TestScoreWeights_Normalize_ArbitraryValues checks that Normalize scales
// arbitrary positive values to sum to 1.0 while preserving ratios.
func TestScoreWeights_Normalize_ArbitraryValues(t *testing.T) {
	w := ScoreWeights{Aesthetic: 2, Sharpness: 3, Face: 1, Composition: 4}
	n := w.Normalize()
	sum := n.Aesthetic + n.Sharpness + n.Face + n.Composition
	if !approxEqual(sum, 1.0, floatTol) {
		t.Errorf("Normalize sum = %v, want 1.0", sum)
	}
	// Ratios must be preserved: Aesthetic/Sharpness should equal 2/3.
	ratio := n.Aesthetic / n.Sharpness
	if !approxEqual(ratio, 2.0/3.0, floatTol) {
		t.Errorf("Normalize ratio Aesthetic/Sharpness = %v, want %v", ratio, 2.0/3.0)
	}
}

// TestScoreWeights_Normalize_AllZero checks the degenerate case where all
// weights are zero — result must be equal weights (0.25 each of 4 fields).
func TestScoreWeights_Normalize_AllZero(t *testing.T) {
	w := ScoreWeights{}
	n := w.Normalize()
	want := 0.25
	for _, v := range []float64{n.Aesthetic, n.Sharpness, n.Face, n.Composition} {
		if !approxEqual(v, want, floatTol) {
			t.Errorf("Normalize all-zero field = %v, want %v", v, want)
		}
	}
}

func TestScoreWeights_Apply(t *testing.T) {
	even := ScoreWeights{Aesthetic: 0.25, Sharpness: 0.25, Face: 0.25, Composition: 0.25}
	tests := []struct {
		name    string
		weights ScoreWeights
		cs      CompositeScore
		want    float64
	}{
		{
			"everything measured",
			ScoreWeights{Aesthetic: 0.3, Sharpness: 0.2, Face: 0.2, Composition: 0.3},
			CompositeScore{AestheticScore: 0.8, SharpnessScore: 0.7, BestFaceSharp: 0.9, FaceCount: 1, VLMComposition: 0.6},
			0.74,
		},
		{"perfectly sharp, no face, not described", DefaultWeights(), CompositeScore{SharpnessScore: 1}, 1},
		{"no face", even, CompositeScore{AestheticScore: 0.6, SharpnessScore: 0.9, VLMComposition: 0.3}, 0.6},
		{"face, not described", even, CompositeScore{SharpnessScore: 0.4, BestFaceSharp: 0.8, FaceCount: 2}, 0.6},
		{"face score without a face", even, CompositeScore{SharpnessScore: 0.4, BestFaceSharp: 0.8}, 0.4},
		{
			"only parts without a weight measured",
			ScoreWeights{Face: 1},
			CompositeScore{AestheticScore: 0.8, SharpnessScore: 0.4},
			0.6,
		},
		{"above the range", even, CompositeScore{AestheticScore: 7, SharpnessScore: 0.5}, 0.75},
		{"nothing measured", even, CompositeScore{FaceCount: 1}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.weights.Apply(tt.cs); !approxEqual(got, tt.want, floatTol) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestClamp01 checks boundary and interior values.
func TestClamp01(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{-1.0, 0.0},
		{0.0, 0.0},
		{0.5, 0.5},
		{1.0, 1.0},
		{1.5, 1.0},
	}
	for _, tc := range cases {
		got := clamp01(tc.in)
		if got != tc.want {
			t.Errorf("clamp01(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
