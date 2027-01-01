package acp

import (
	"cullsnap/internal/agent"
	"strings"
	"testing"

	sdk "github.com/coder/acp-go-sdk"
	"github.com/stretchr/testify/assert"
)

func TestOnlyAnOfferedModelIsTakenForTheOneInUse(t *testing.T) {
	long := strings.Repeat("m", maxModelID+1)
	category := sdk.SessionConfigOptionCategoryModel
	offer := func(current string) []sdk.SessionConfigOption {
		return []sdk.SessionConfigOption{{Select: &sdk.SessionConfigOptionSelect{
			Id: "model", Name: "Model", Category: &category, CurrentValue: sdk.SessionConfigValueId(current),
			Options: sdk.SessionConfigSelectOptions{Ungrouped: &sdk.SessionConfigSelectOptionsUngrouped{
				{Value: "small", Name: "Small"},
				{Value: sdk.SessionConfigValueId(long), Name: "Long"},
			}},
		}}}
	}
	for name, tt := range map[string]struct{ current, want string }{
		"offered":     {"small", "small"},
		"not offered": {"other", ""},
		"too long":    {long, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c := &conversation{}
			c.takeOptions(offer(tt.current))
			models, current := c.Models()
			assert.Equal(t, []agent.Model{{ID: "small", Name: "Small"}}, models)
			assert.Equal(t, tt.want, current)
		})
	}
}
