package actions_test

import (
	"cullsnap/internal/actions"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAskingThePersonToActChangesNothing(t *testing.T) {
	c, d := newDesk(t)
	c.scope.kind = actions.Session
	for _, call := range []struct {
		tool, args, kind string
		files            int
	}{
		{"rejects_move_request", `{"reason":"blurred"}`, actions.AskRejects, 0},
		{"similar_move_request", `{}`, actions.AskSimilar, 1},
		{"export_request", `{"ids":["p1","p1","p3"]}`, actions.AskExport, 2},
	} {
		d.asked = actions.Ask{}
		answer, err := c.at(d, call.tool, call.args)
		if call.files == 0 {
			continue
		}
		assert.NoError(t, err, call.tool)
		assert.Contains(t, answer, `"status":"waiting"`)
		assert.Equal(t, call.kind, d.asked.Kind)
		assert.Len(t, d.asked.Files, call.files, call.tool)
		assert.Equal(t, call.files, d.asked.Count)
	}

	_, err := c.at(d, "cloud_analysis_request", `{}`)
	assert.Equal(t, actions.CodeRefused, code(t, err), "no provider")
	c.lib.paid = true
	_, err = c.at(d, "cloud_analysis_request", `{"scope":"picked"}`)
	assert.NoError(t, err)
	assert.Equal(t, "picked", d.asked.Scope)
	_, err = c.at(d, "cloud_analysis_request", `{"scope":"every"}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err))
	_, err = c.at(d, "cloud_analysis_request", `{"reason":"`+strings.Repeat("x", 201)+`"}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err))
}
