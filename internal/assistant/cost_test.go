package assistant

import (
	"cullsnap/internal/agent"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheCostOfAConversationIsTold(t *testing.T) {
	var told []CostEvent
	emit := func(name string, data any) {
		if event, ok := data.(CostEvent); ok && name == EventCost {
			told = append(told, event)
		}
	}
	of := func(limit int) *conversation {
		return &conversation{
			m: &Manager{deps: Deps{Emit: emit}}, turn: &turnState{},
			who: Assistant{Money: func() (int, int) { return limit, limit }},
		}
	}
	report := func(c *conversation, cost float64) {
		c.Context(agent.ContextUsage{Cost: &cost, CostCurrency: "USD"})
	}

	c := of(50)
	report(c, 0.101) // rounded up
	report(c, 0.12)  // a second request, and no cent more for a rounding error
	c.cost = 0       // what runs the conversation after a pause counts from nothing
	report(c, 0.05)
	assert.Equal(t, []CostEvent{{Spent: 11, Limit: 50}, {Spent: 12, Limit: 50}, {Spent: 17, Limit: 50}}, told)

	told = nil
	report(of(50), 0.07) // 0.07*100 is a little more than 7
	assert.Equal(t, []CostEvent{{Spent: 7, Limit: 50}}, told)

	told = nil
	raised := of(100)
	raised.total = 0.5
	raised.grant() // stopped at once, so no request tells the new limit
	assert.Equal(t, []CostEvent{{Spent: 50, Limit: 100}}, told)

	told = nil
	report(of(0), 0.1) // counted in tokens
	assert.Empty(t, told)
}
