package app

import (
	"cullsnap/internal/actions"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Whether an agent may ask for a setting is decided with the setting, in
// actions.AskableSettings, and never left open by default.
func TestEverySettingSaysWhetherCallersMayAsk(t *testing.T) {
	askable := actions.AskableSettings()
	for key := range appSettings {
		assert.Contains(t, askable, key, "add %q to actions.AskableSettings", key)
	}
	for key := range askable {
		assert.Contains(t, appSettings, key, "%q is not a setting any more", key)
	}
}
