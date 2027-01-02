package cli

import (
	"cullsnap/internal/connect/command"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestACommandLineBecomesParameters(t *testing.T) {
	// With a drive letter on Windows, or it is not a full path there.
	dir, err := filepath.Abs(filepath.Join(string(filepath.Separator), "shoot"))
	require.NoError(t, err)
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
		// Paths that come as JSON start where the command was typed too.
		{[]string{"photo", "details", "--input", "-"}, `{"ids":["p1","a.jpg"],"folder":"sub"}`, `{"ids":["p1",` + path("a.jpg") + `],"folder":` + path("sub") + `}`},
		{[]string{"marks", "set", "--input", "-"}, `{"photos":[{"id":"a.jpg"},{"id":"p2"}]}`, `{"photos":[{"id":` + path("a.jpg") + `},{"id":"p2"}]}`},
		{[]string{"photo", "details", "--", "-"}, "p9", `{"ids":[` + path("-") + `]}`},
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
		{"photos", "list", "--folder", ""},
		{"photos", "list", "--folder="},
		{"photos", "list", "--to", "out"},
		{"photo", "view", "p1"},
		{"photo", "view", "p1", "--to="},
	} {
		_, err := read(line, "/shoot", []byte("[1]"))
		assert.Error(t, err, line)
	}
}

// Without a current folder a bare name must not mean a photo of the folder that
// CullSnap shows.
func TestNothingRelativeWithoutAFolderOfOnesOwn(t *testing.T) {
	for _, line := range [][]string{
		{"marks", "set", "one.jpg", "--flag", "rejected", "--reason", "r"},
		{"photos", "list", "--folder", "sub"},
		{"photo", "details", "--input", "-"},
	} {
		_, err := read(line, "", []byte(`{"ids":["one.jpg"]}`))
		assert.Error(t, err, line)
	}
	_, err := read([]string{"photo", "details", "p1"}, "", nil)
	assert.NoError(t, err)
}

// Every command whose arguments may be paths has to say so, as that is what
// makes a path start where the command was typed.
func TestWhichArgumentsArePaths(t *testing.T) {
	var with []string
	for _, c := range Commands() {
		if c.Args != nil && c.Args.Paths {
			assert.Contains(t, c.Args.Help, "path", c.Tool)
			with = append(with, c.Tool)
		}
	}
	assert.Equal(t, []string{"faces_view", "marks_set", "marks_undo", "photo_details", "photo_view", "window_show"}, with)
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

func TestSeveralIdsInOneWordAreThatMany(t *testing.T) {
	c, err := read([]string{"export", "request", "--ids", "p7,p8", "--ids", "p9"}, "/shoot", nil)
	require.NoError(t, err)
	assert.Equal(t, []any{"p7", "p8", "p9"}, c.params["ids"])

	// A file name may hold a comma.
	name := filepath.Join(t.TempDir(), "a,b.jpg")
	c, err = read([]string{"export", "request", "--ids", name}, t.TempDir(), nil)
	require.NoError(t, err)
	assert.Equal(t, []any{name}, c.params["ids"])
}

func TestAMissingFlagIsNamed(t *testing.T) {
	_, err := read([]string{"marks", "set", "p1", "--flag", "picked"}, "/shoot", nil)
	require.ErrorContains(t, err, "--reason is needed: why")
	_, err = read([]string{"setting-change", "request", "--setting", "exportRAW"}, "/shoot", nil)
	require.ErrorContains(t, err, "--value is needed")
	assert.Contains(t, help(commandOf(t, "marks", "set")), "as the person will read it (needed)")
	assert.Contains(t, help(commandOf(t, "export", "request")), "(repeat the flag for more than one)")
}

func commandOf(t *testing.T, words ...string) *command.Command {
	t.Helper()
	c, err := read(append(words, "--help"), "", nil)
	require.NoError(t, err)
	require.NotNil(t, c.command)
	return c.command
}
