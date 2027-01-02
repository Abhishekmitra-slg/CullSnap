package actions_test

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// facesOff takes away who is on the photos from the caller.
func facesOff(c *caller) {
	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Faces, Value: permission.Deny}}
}

func TestFacesView(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")

	answer, reply, err := c.call("faces_view", `{"id":"p1"}`)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"id": "p1", "total": 2.0, "faces": []any{
		map[string]any{"person": "person1", "eyes": "closed", "width": 300.0, "height": 320.0},
		map[string]any{"width": 300.0, "height": 320.0},
	}}, answer)
	assert.Len(t, reply.Images, 2)

	assert.Empty(t, c.ok("faces_view", `{"id":"p2"}`)["faces"])

	c.lib.crowd = 10
	answer, reply, err = c.call("faces_view", `{"id":"p1"}`)
	require.NoError(t, err)
	assert.Equal(t, 12.0, answer["total"], "what is left out shows")
	assert.Len(t, answer["faces"], 8)
	assert.Len(t, reply.Images, 8)

	c.lib.broken = file("-dunes.jpg")
	_, _, err = c.call("faces_view", `{"id":"p2"}`)
	assert.Equal(t, actions.CodeFailed, code(t, err))
	assert.NotContains(t, err.Error(), secretName)

	facesOff(c)
	_, _, err = c.call("faces_view", `{"id":"p1"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestPeopleList(t *testing.T) {
	answer := newCaller(t).ok("people_list", "")
	assert.Equal(t, map[string]any{"people": []any{
		map[string]any{"id": "person1", "photos": 2.0},
		map[string]any{"id": "person2", "photos": 1.0},
	}}, answer)
}

func TestSimilarList(t *testing.T) {
	c := newCaller(t)
	answer := c.ok("similar_list", "{}")
	assert.Equal(t, map[string]any{"total": 1.0, "groups": []any{map[string]any{
		"group": "group1",
		"photos": []any{
			map[string]any{"id": "p1", "stays": true},
			map[string]any{"id": "p2"},
		},
	}}}, answer)
	assert.Empty(t, c.ok("similar_list", `{"cursor":"7"}`)["groups"])
	_, _, err := c.call("similar_list", `{"limit":51}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err))
}

func TestRankingsList(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	answer := c.ok("rankings_list", "{}")
	// A photo that left the folder is left out, and a pair stands once.
	assert.Equal(t, map[string]any{"total": 1.0, "rankings": []any{map[string]any{
		"person":     "person1",
		"best_first": []any{map[string]any{"id": "p3"}, map[string]any{"id": "p1"}},
	}}}, answer)

	facesOff(c)
	_, _, err := c.call("rankings_list", "{}")
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestStartingAndStoppingWork(t *testing.T) {
	c := newCaller(t)
	assert.Equal(t, map[string]any{"stopped": false}, c.ok("analysis_stop", ""), "nothing was started")

	assert.Equal(t, map[string]any{"status": "started"}, c.ok("analysis_start", ""))
	assert.Equal(t, map[string]any{"status": "started"}, c.ok("similar_find", ""))
	assert.Equal(t, map[string]any{"stopped": true}, c.ok("analysis_stop", ""))
	assert.ElementsMatch(t, []string{"analysis", "search"}, c.lib.stopped)
	assert.Equal(t, map[string]any{"stopped": false}, c.ok("analysis_stop", ""))

	c.lib.busy = actions.Errorf(actions.CodeBusy, "an analysis runs already")
	for _, tool := range []string{"analysis_start", "similar_find"} {
		_, _, err := c.call(tool, "")
		assert.Equal(t, actions.CodeBusy, code(t, err), tool)
	}
}

func TestACallerStopsOnlyItsOwnWork(t *testing.T) {
	c := newCaller(t)
	c.ok("analysis_start", "")
	other := &otherScope{c.scope}
	reply, err := c.list.Invoke(context.Background(), other, "analysis_stop", nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"stopped":false}`, string(reply.JSON))
	assert.Empty(t, c.lib.stopped)
}

// otherScope is another caller on the same folder.
type otherScope struct{ *scope }

func (s *otherScope) Caller() actions.Caller {
	return actions.Caller{ID: "c2", Kind: s.kind, Name: "Other"}
}
