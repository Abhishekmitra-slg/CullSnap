package actiongen

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/command"
	"cullsnap/internal/permission"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A generated file that was edited by hand, or that a change of the list left
// behind, fails here as well as in CI.
func TestGeneratedFilesAreUpToDate(t *testing.T) {
	list, err := List()
	require.NoError(t, err)
	files, err := Files(list)
	require.NoError(t, err)
	require.Len(t, files, 3)
	for path, want := range files {
		got, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(path)))
		require.NoError(t, err, path)
		// Compared as text: Windows checkouts may change the line endings.
		assert.Equal(t, string(want), strings.ReplaceAll(string(got), "\r\n", "\n"),
			"%s is out of date: run `make generate`", path)
	}
}

type record struct {
	ID    string `json:"id"`
	Stars *int   `json:"stars,omitempty"`
}

type answer struct{}

// fixedLength has a schema with a length, which the generator does not know.
type fixedLength struct {
	Sides [2]int `json:"sides"`
}

// listOf makes a list of one action that takes P.
func listOf[P any](t *testing.T, id, main string) *actions.List {
	t.Helper()
	list, err := actions.NewList(actions.Define(actions.Spec{
		ID: id, Title: "Title", Description: "Description", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone, Main: main,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(context.Context, *actions.Call, P) (answer, error) { return answer{}, nil }))
	require.NoError(t, err)
	return list
}

func TestCommandsThatCanBeMade(t *testing.T) {
	type params struct {
		Records []record `json:"the_records"`
		Names   []string `json:"names,omitempty"`
		Least   float64  `json:"least_score,omitempty"`
		Maybe   *bool    `json:"maybe,omitempty"`
	}
	files, err := Files(listOf[params](t, "some_things.do_it", "the_records"))
	require.NoError(t, err)
	source := string(files[CommandsPath])
	for _, want := range []string{
		`Words: []string{"some-things", "do-it"}`,
		`Args:  &command.Args{Field: "the_records", Item: "id", Kind: command.Text, Many: true, Required: true`,
		`{Name: "least-score", Field: "least_score", Kind: command.Number`,
		`{Name: "maybe", Field: "maybe", Kind: command.Switch`,
		`{Name: "names", Field: "names", Kind: command.Text, Many: true`,
		`{Name: "stars", Field: "stars", Kind: command.Integer`,
	} {
		assert.Contains(t, source, want)
	}
}

func TestCommandsThatCannotBeMade(t *testing.T) {
	type nested struct {
		Where struct {
			Name string `json:"name"`
		} `json:"where"`
	}
	type table struct {
		Values map[string]int `json:"values"`
	}
	type secondList struct {
		Records []record `json:"records"`
	}
	type nameless struct {
		Records []struct {
			Name string `json:"name"`
		} `json:"records"`
	}
	type listInRecord struct {
		Records []struct {
			ID   string   `json:"id"`
			Tags []string `json:"tags"`
		} `json:"records"`
	}
	type reserved struct {
		Folder string `json:"folder"`
	}
	type input struct {
		Input string `json:"input"`
	}
	type twice struct {
		Records []record `json:"records"`
		Stars   int      `json:"stars"`
	}
	tests := map[string]struct {
		list *actions.List
		want string
	}{
		"a record as a parameter":       {listOf[nested](t, "a.b", ""), "not text, a number"},
		"a table as a parameter":        {listOf[table](t, "a.b", ""), "not text, a number"},
		"records that are not the main": {listOf[secondList](t, "a.b", ""), "not text, a number"},
		"records without an id":         {listOf[nameless](t, "a.b", "records"), "need a text field id"},
		"a list inside a record":        {listOf[listInRecord](t, "a.b", "records"), "can't hold a list"},
		"a flag every command has":      {listOf[reserved](t, "a.b", ""), "--folder is taken"},
		"a flag for JSON parameters":    {listOf[input](t, "a.b", ""), "--input is taken"},
		"a keyword nobody understands":  {listOf[fixedLength](t, "a.b", ""), `uses "maxItems"`},
		"one flag from two places":      {listOf[twice](t, "a.b", "records"), "--stars is taken"},
		"a command of the pipe":         {listOf[answer](t, "open.folder", ""), "a command of its own"},
		"a command that waits":          {listOf[answer](t, "jobs.wait", ""), "a command of its own"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Files(tc.list)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestCompare(t *testing.T) {
	const old = `{"version":1,"tools":[{"name":"photos_list","available":true,"main":"photos",
		"assistant":{"most":"allow"},"connection":{"most":"allow"},
		"parameters":{"type":"object","additionalProperties":false,"required":["folder"],"properties":{
			"folder":{"type":"string"},"order":{"type":"string","enum":["time","score"]},
			"photos":{"type":["null","array"],"items":{"type":"object","properties":{"id":{"type":"string"}}}}}},
		"result":{"type":"object","required":["total"],"properties":{"total":{"type":"integer"},"rows":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"}}}}}}},
		{"name":"later","available":false}]}`
	tests := map[string]struct {
		replace, with string
		want          []string
	}{
		"nothing changed": {},
		"a parameter renamed": {
			`"folder":{"type":"string"},`, `"dir":{"type":"string"},`,
			[]string{"photos_list: parameter.folder is gone"},
		},
		"a result field renamed": {
			`"total":`, `"count":`,
			[]string{"photos_list: result.total is gone"},
		},
		"a field of a record renamed": {
			`"rows":{"type":"array","items":{"type":"object","properties":{"id":`, `"rows":{"type":"array","items":{"type":"object","properties":{"key":`,
			[]string{"photos_list: result.rows.items.id is gone"},
		},
		"a result of another type": {
			`"total":{"type":"integer"}`, `"total":{"type":"string"}`,
			[]string{"photos_list: result.total has another type: integer before, string now"},
		},
		"a newly required parameter": {
			`"required":["folder"]`, `"required":["folder","order"]`,
			[]string{"photos_list: parameter.order is newly required"},
		},
		"a parameter no longer required": {`"required":["folder"],`, ``, nil},
		"a new parameter":                {`"order":`, `"limit":{"type":"integer"},"order":`, nil},
		"a new required parameter": {
			`"required":["folder"],"properties":{`, `"required":["folder","limit"],"properties":{"limit":{"type":"integer"},`,
			[]string{"photos_list: parameter.limit is newly required"},
		},
		"a fixed value gone": {
			`["time","score"]`, `["time"]`,
			[]string{"photos_list: parameter.order no longer takes score"},
		},
		"a fixed value more": {`["time","score"]`, `["time","score","stars"]`, nil},
		"extra fields now allowed": {
			`"additionalProperties":false`, `"additionalProperties":true`,
			[]string{"photos_list: parameter.additionalProperties has another type"},
		},
		"a tool renamed": {
			`"name":"photos_list"`, `"name":"photos_all"`,
			[]string{"the tool photos_list is gone"},
		},
		"a tool without its handler": {
			`"available":true`, `"available":false`,
			[]string{"the tool photos_list is gone"},
		},
		"other plain arguments": {
			`"main":"photos"`, `"main":""`,
			[]string{`photos_list: its plain arguments were "photos" and are ""`},
		},
		"closed to programs": {
			`"connection":{"most":"allow"}`, `"connection":{"most":"deny"}`,
			[]string{"the tool photos_list is closed to programs"},
		},
		"closed to assistants only": {`"assistant":{"most":"allow"}`, `"assistant":{"most":"deny"}`, nil},
		"a field not always there": {
			`"required":["total"],`, ``,
			[]string{"photos_list: result.total is not always there any more"},
		},
		"a tool nobody had":     {`{"name":"later","available":false}`, `{"name":"new","available":true}`, nil},
		"a break that is meant": {`"version":1,"tools":[{"name":"photos_list"`, `"version":2,"tools":[{"name":"other"`, nil},
		"the version taken back": {
			`"version":1`, `"version":0`,
			[]string{"the tools' version went down from 1 to 0"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			now := old
			if tc.replace != "" {
				require.Contains(t, old, tc.replace)
				now = strings.Replace(old, tc.replace, tc.with, 1)
			}
			got, err := Compare([]byte(old), []byte(now))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	_, err := Compare([]byte("{"), []byte(old))
	assert.Error(t, err)
	_, err = Compare([]byte(old), []byte("{"))
	assert.Error(t, err)
}

func TestOnlyKnownKeywords(t *testing.T) {
	plain := func(schema string) any {
		var v any
		require.NoError(t, json.Unmarshal([]byte(schema), &v))
		return v
	}
	assert.NoError(t, known(plain(`{"type":"object","additionalProperties":false,"required":["a"],
		"properties":{"a":{"type":"string","enum":["x"],"description":"d"},"b":{"type":"array","items":{"type":"integer"}}}}`)))
	for _, schema := range []string{
		`{"type":"object","properties":{"a":{"type":"array","maxItems":5}}}`,
		`{"type":"array","items":{"type":"string","maxItems":5}}`,
		`{"type":"object","additionalProperties":{"maxItems":5}}`,
	} {
		assert.ErrorContains(t, known(plain(schema)), `"maxItems"`, schema)
	}
}

func TestFixedValuesReachTheCommand(t *testing.T) {
	kind, values, err := kindOf("order", &jsonschema.Schema{Type: "string", Enum: []any{"time", "score"}})
	require.NoError(t, err)
	assert.Equal(t, command.Text, kind)
	assert.Equal(t, []string{"time", "score"}, values)
	_, _, err = kindOf("n", &jsonschema.Schema{Type: "integer", Enum: []any{1}})
	assert.ErrorContains(t, err, "not text")

	source, err := commandsFile([]command.Command{{
		Words: []string{"a", "b"},
		Args:  &command.Args{Field: "x", Kind: command.Text, Values: []string{"one"}},
		Flags: []command.Flag{{Name: "order", Field: "order", Kind: command.Text, Values: []string{"time", "score"}}},
	}})
	require.NoError(t, err)
	assert.Contains(t, string(source), `Values: []string{"time", "score"}`)
	assert.Contains(t, string(source), `Values: []string{"one"}`)
}

func TestAToolThatStartsSwitchedOffSaysSo(t *testing.T) {
	list, err := actions.NewList(actions.Planned(actions.Spec{
		ID: "a.b", Title: "Title", Description: "Description", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Deny, permission.Allow)),
	}))
	require.NoError(t, err)
	a, ok := list.Tool("a_b")
	require.True(t, ok)
	assert.Equal(t, "Switched off at first. You can switch it on.", needs(a))
}
