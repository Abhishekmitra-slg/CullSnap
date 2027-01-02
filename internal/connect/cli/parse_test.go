package cli

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestACommandLineBecomesParameters(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "shoot")
	path := func(name string) string {
		written, err := json.Marshal(filepath.Join(dir, name))
		require.NoError(t, err)
		return string(written)
	}
	for _, test := range []struct {
		line  []string
		input string
		want  string
	}{
		{[]string{"photos", "list"}, "", `{}`},
		{[]string{"photos", "list", "--min-stars", "3", "--reverse", "--order=stars"}, "", `{"min_stars":3,"order":"stars","reverse":true}`},
		{[]string{"photos", "list", "--exported=false", "--json"}, "", `{"exported":false}`},
		{[]string{"photos", "list", "--folder", "sub"}, "", `{"folder":` + path("sub") + `}`},
		{[]string{"photo", "details", "p1", "a.jpg"}, "", `{"ids":["p1",` + path("a.jpg") + `]}`},
		{[]string{"photo", "details", "-"}, "p2\r\n\nb.jpg", `{"ids":["p2",` + path("b.jpg") + `]}`},
		{[]string{"photo", "details", "--", "--odd.jpg"}, "", `{"ids":[` + path("--odd.jpg") + `]}`},
		{
			[]string{"marks", "set", "p1", "p2", "--flag", "picked", "--reason", "-1 stop, still good"},
			"",
			`{"photos":[{"flag":"picked","id":"p1","reason":"-1 stop, still good"},{"flag":"picked","id":"p2","reason":"-1 stop, still good"}]}`,
		},
		{[]string{"marks", "set", "--input", "-"}, `{"photos":[]}`, `{"photos":[]}`},
		{[]string{"requests", "status", "r1"}, "", `{"request":"r1"}`},
	} {
		c, err := read(test.line, dir, []byte(test.input))
		require.NoError(t, err, test.line)
		got, err := json.Marshal(c.params)
		require.NoError(t, err)
		assert.JSONEq(t, test.want, string(got), test.line)
	}
}

func TestAWrongCommandLineIsSaid(t *testing.T) {
	for _, line := range [][]string{
		{"photos", "delete"},
		{"photos", "list", "p1"},
		{"photos", "list", "--nothing"},
		{"photos", "list", "-x"},
		{"photos", "list", "--limit"},
		{"photos", "list", "--limit", "many"},
		{"requests", "status", "a", "b"},
		{"marks", "set", "--flag", "picked"},
		{"photo", "details", "p1", "--input", "-"},
		{"photo", "details", "--input", "file.json"},
		{"photo", "details", "--input", "-"},
	} {
		_, err := read(line, "/shoot", []byte("[1]"))
		assert.Error(t, err, line)
	}
}

// Every command whose arguments may be paths has to say so, as that is what
// makes a path start where the command was typed.
func TestWhichArgumentsArePaths(t *testing.T) {
	var with []string
	for _, c := range Commands() {
		if c.Args != nil && (c.Args.Field == "ids" || c.Args.Item == "id") {
			assert.Contains(t, c.Args.Help, "path", c.Tool)
			with = append(with, c.Tool)
		}
	}
	assert.NotEmpty(t, with)
}

// A name of a file is anybody's words, and a terminal obeys some of them.
func TestNothingInAnAnswerWritesToTheTerminal(t *testing.T) {
	const name = "a\u001b]0;x\u0007\u009b2J\u202egpj.exe"
	data, err := json.Marshal(map[string]any{"photos": []map[string]any{{"id": "p1", "path": name}}, "total": 1})
	require.NoError(t, err)
	written, err := text(data)
	require.NoError(t, err)
	for _, r := range []string{"\u001b", "\u0007", "\u009b", "\u202e"} {
		assert.NotContains(t, written, r)
		assert.NotContains(t, string(escaped(data)), r)
	}
	var same, before any
	require.NoError(t, json.Unmarshal(escaped(data), &same))
	require.NoError(t, json.Unmarshal(data, &before))
	assert.Equal(t, before, same)
}

func TestAnAnswerAsATable(t *testing.T) {
	written, err := text([]byte(`{"photos":[{"id":"p1","stars":3},{"id":"p22","people":["person1","person2"]}],"total":2}`))
	require.NoError(t, err)
	assert.Equal(t, "id   stars  people\np1   3\np22         person1, person2\ntotal: 2\n", written)
	assert.Equal(t, "id …\n", cut("id   stars\n", 4))
}
