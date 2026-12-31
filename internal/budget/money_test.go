package budget_test

import (
	"cullsnap/internal/budget"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPriceOf(t *testing.T) {
	// $0.10 and $0.50 per million tokens.
	price := budget.Price{Input: 100, Output: 500, Known: true}
	tests := []struct {
		name          string
		price         budget.Price
		input, output int64
		want          budget.Amount
	}{
		{"known", price, 1_000_000, 1_000_000, budget.Amount{InputTokens: 1_000_000, OutputTokens: 1_000_000, Cost: 600_000_000}},
		{"unknown", budget.Price{Input: 100, Output: 500}, 10, 20, budget.Amount{InputTokens: 10, OutputTokens: 20}},
		{"negative", price, -5, -1, budget.Amount{}},
		{"huge", price, math.MaxInt64, math.MaxInt64, budget.Amount{InputTokens: 1 << 50, OutputTokens: 1 << 50, Cost: 1 << 50}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.price.Of(tc.input, tc.output))
		})
	}
}
