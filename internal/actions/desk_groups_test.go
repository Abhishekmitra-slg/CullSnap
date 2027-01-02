package actions

import (
	"cullsnap/internal/permission"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Switching a permission off ends the requests under it, and no others.
func TestEveryRequestFallsUnderItsPermission(t *testing.T) {
	under := map[permission.Group][]string{
		permission.Move:     {AskRejects, AskSimilar},
		permission.Export:   {AskExport},
		permission.Paid:     {AskPaid},
		permission.Marks:    {AskKeep, AskRatings},
		permission.People:   {AskName, AskHide, AskMerge},
		permission.Faces:    {AskName, AskHide, AskMerge},
		permission.Photos:   {AskName, AskHide, AskMerge},
		permission.Open:     {AskOpen},
		permission.Bring:    {AskImport, AskCloud},
		permission.Settings: {AskSetting, AskInstall, AskShow},
		permission.Lists:    nil,
		permission.Analysis: nil,
	}
	kinds := []string{
		AskRejects, AskSimilar, AskExport, AskPaid, AskKeep, AskRatings, AskName, AskHide, AskMerge,
		AskOpen, AskImport, AskCloud, AskSetting, AskInstall, AskShow,
	}
	for _, group := range permission.Groups() {
		var closed []string
		for _, kind := range kinds {
			if AskUnder(kind, group) {
				closed = append(closed, kind)
			}
		}
		assert.Equal(t, under[group], closed, group)
	}
}
