package dedupe

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKeepReason(t *testing.T) {
	claims := func(sharp, exposure float64) []keepClaim {
		return []keepClaim{{"Sharpest", sharp, weightSharpness}, {"Best exposure", exposure, weightExposure}}
	}
	candidate := func(pixels int, weighted float64, c []keepClaim) keepCandidate {
		return keepCandidate{score: &photoScores{pixels: pixels}, weighted: weighted, claims: c}
	}
	tests := []struct {
		name       string
		best       keepCandidate
		others     []keepCandidate
		copies     []int // pixels of the photos that could not be kept
		unmeasured int
		want       string
	}{
		{
			name: "the measure that put it ahead", best: candidate(10, 0.9, claims(1, 0.5)),
			others: []keepCandidate{candidate(10, 0.4, claims(0, 0.4))}, want: "Sharpest",
		},
		{
			name: "not a measure another leads in", best: candidate(10, 0.9, claims(0.8, 1)),
			others: []keepCandidate{candidate(10, 0.4, claims(0, 0)), candidate(10, 0.2, claims(1, 0))}, want: "Best exposure",
		},
		{
			name: "nothing sets it apart", best: candidate(10, 0.5, claims(0.5, 0.5)),
			others: []keepCandidate{candidate(10, 0.5, claims(0.5, 0.5))}, want: "Best overall",
		},
		{name: "the others are smaller", best: candidate(10, 0.9, claims(0, 0)), copies: []int{5}, want: "Full size"},
		{name: "the others lack the RAW", best: candidate(math.MaxInt, 0.9, claims(0, 0)), copies: []int{10}, want: "Has the RAW"},
		{name: "the others are saved again", best: candidate(10, 0.9, claims(0, 0)), copies: []int{10}, want: "Original file"},
		{
			name: "one could not be measured", best: candidate(10, 0.9, claims(1, 1)),
			others: []keepCandidate{candidate(10, 0.4, claims(0, 0))}, unmeasured: 1, want: "Best overall",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eligible := append([]keepCandidate{tt.best}, tt.others...)
			var scores []*photoScores
			for _, c := range eligible {
				scores = append(scores, c.score)
			}
			for _, pixels := range tt.copies {
				scores = append(scores, &photoScores{pixels: pixels})
			}
			assert.Equal(t, tt.want, keepReason(scores, eligible, tt.best.score, len(scores)+tt.unmeasured))
		})
	}
}
