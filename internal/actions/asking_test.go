package actions_test

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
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

func TestAskingForAChangeToPeopleAndMarks(t *testing.T) {
	c, d := newDesk(t)
	c.scope.kind = actions.Session
	c.ok("people_list", "")

	_, err := c.at(d, "people_set", `{"person":"person1","name":"Asha"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err), "a name the person did not write")
	quoting := &quoting{desk: d, said: "the bride is Asha"}
	for args, want := range map[string]actions.Code{
		`{"person":"person1","name":"Asha"}`:             "",
		`{"person":"person1","name":"asha"}`:             actions.CodeRefused,
		`{"person":"person1","name":"Bo"}`:               actions.CodeRefused,
		`{"person":"person1"}`:                           actions.CodeInvalid,
		`{"person":"person1","name":"Asha","hide":true}`: actions.CodeInvalid,
		`{"person":"person9","hide":true}`:               actions.CodeUnknownID,
	} {
		_, err = c.list.Invoke(t.Context(), quoting, "people_set", []byte(args))
		if want == "" {
			assert.NoError(t, err, args)
			assert.Equal(t, "Asha", d.asked.Name)
			continue
		}
		assert.Equal(t, want, code(t, err), args)
	}
	_, err = c.at(d, "people_set", `{"person":"person2","hide":true}`)
	assert.NoError(t, err)
	assert.Equal(t, actions.AskHide, d.asked.Kind)

	_, err = c.at(d, "people_merge", `{"person":"person1","into":"person1"}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err))
	_, err = c.at(d, "people_merge", `{"person":"person2","into":"person1"}`)
	assert.NoError(t, err)
	assert.Len(t, d.asked.People, 2)

	_, err = c.at(d, "similar_keep_set", `{"id":"p1"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err), "stays already")
	_, err = c.at(d, "similar_keep_set", `{"id":"p2"}`)
	assert.NoError(t, err)
	_, err = c.at(d, "similar_keep_set", `{"id":"p3"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err), "in no group")

	_, err = c.at(d, "rating_conflict_set", `{}`)
	assert.Equal(t, actions.CodeRefused, code(t, err), "nothing differs")
	c.lib.conflicts = []string{file("-boat.jpg")}
	answer := c.ok("rating_conflicts_list", "")
	assert.Equal(t, 1.0, answer["total"])
	_, err = c.at(d, "rating_conflict_set", `{}`)
	assert.NoError(t, err)
	assert.Equal(t, actions.AskRatings, d.asked.Kind)
}

// quoting is a caller that the person has written to.
type quoting struct {
	*desk
	said string
}

func (q *quoting) Quoted(text string) bool { return strings.Contains(q.said, text) }

func TestAskingToBringPhotosAndChangeSettings(t *testing.T) {
	c, d := newDesk(t)
	c.scope.kind = actions.Session

	shoots := c.ok("shoots_list", "")["shoots"].([]any)
	assert.Len(t, shoots, 1)
	assert.Len(t, c.ok("settings_list", "")["settings"], 2)

	for tool, call := range map[string]struct{ args, kind string }{
		"folder_open_request":    {`{"shoot":"folder1"}`, actions.AskOpen},
		"import_request":         {`{}`, actions.AskImport},
		"cloud_download_request": {`{}`, actions.AskCloud},
		"install_request":        {`{}`, actions.AskInstall},
		"setting_change_request": {`{"setting":"exportRAW","value":"true"}`, actions.AskSetting},
		"settings_show_request":  {`{"section":"aiProviders"}`, actions.AskShow},
	} {
		_, err := c.at(d, tool, call.args)
		assert.NoError(t, err, tool)
		assert.Equal(t, call.kind, d.asked.Kind, tool)
	}

	for args, want := range map[string]actions.Code{
		`{"setting":"autoUpdate","value":"false"}`:    actions.CodeRefused,
		`{"setting":"ExportRAW","value":"true"}`:      actions.CodeRefused,
		`{"setting":"exportRAW","value":"false"}`:     actions.CodeRefused,
		`{"setting":"exportRAW","value":"sometimes"}`: actions.CodeInvalid,
	} {
		_, err := c.at(d, "setting_change_request", args)
		assert.Equal(t, want, code(t, err), args)
	}
	_, err := c.at(d, "settings_show_request", `{"section":"aiAssistants"}`)
	assert.Equal(t, actions.CodeInvalid, code(t, err), "its own limits")
	_, err = c.at(d, "folder_open_request", `{"shoot":"folder9"}`)
	assert.Equal(t, actions.CodeUnknownID, code(t, err))
}

func TestNothingIsAskedAboutPeopleWithFacesSwitchedOff(t *testing.T) {
	c, d := newDesk(t)
	c.scope.kind = actions.Session
	c.ok("people_list", "")
	c.scope.rules = []permission.Rule{{Origin: permission.Assistant, CallerID: "c1", Group: permission.Faces, Value: permission.Deny}}
	for tool, args := range map[string]string{
		"people_set":   `{"person":"person1","hide":true}`,
		"people_merge": `{"person":"person1","into":"person2"}`,
	} {
		_, err := c.at(d, tool, args)
		assert.Equal(t, actions.CodeRefused, code(t, err), tool)
	}
	assert.Empty(t, d.asked.Kind)
}
