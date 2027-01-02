package app

import (
	"bytes"
	"context"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/cli"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/review"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	cullImage "cullsnap/internal/image"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type shell struct {
	t           *testing.T
	config, id  string
	dir, folder string
}

func (s shell) run(input string, line ...string) (out, said string, code int) {
	s.t.Helper()
	var o, e bytes.Buffer
	code = pipe.Command(s.config, "v1", append(line, "--connection", s.id), pipe.Terminal{Dir: s.dir},
		strings.NewReader(input), &o, &e)
	return o.String(), e.String(), code
}

func newShell(t *testing.T) (*App, shell) {
	t.Helper()
	a, config := newConnectedApp(t)
	c, err := a.programs.manager.Create("Test", connect.Programs()[0], connect.ConsentVersion)
	require.NoError(t, err)
	folder, _ := a.agents.shown.Load().(string)
	// A picture that can be looked at; the fixture's photo holds details only.
	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "one.jpg"), picture.Bytes(), 0o600))
	thumbs, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = thumbs
	return a, shell{t: t, config: config, id: c.ID, dir: folder, folder: folder}
}

var anyRequest = regexp.MustCompile(`"r\d+"`)

// A command and the tool of the same name are one thing, however they are asked.
func TestACommandAnswersAsItsToolDoes(t *testing.T) {
	a, s := newShell(t)
	toPipe, programOut := io.Pipe()
	programIn, fromPipe := io.Pipe()
	go func() {
		pipe.Run(s.config, s.id, toPipe, fromPipe, io.Discard)
		_ = fromPipe.Close()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.IOTransport{Reader: programIn, Writer: programOut}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	photo := filepath.Join(s.folder, "one.jpg")
	// A command without a line here fails the test.
	examples := map[string]struct {
		line []string
		args map[string]any
	}{
		"instructions_read":     {},
		"jobs_list":             {},
		"shoot_summary":         {},
		"faces_view":            {line: []string{"one.jpg", "--to", t.TempDir()}, args: map[string]any{"id": photo}},
		"people_list":           {},
		"similar_list":          {},
		"rankings_list":         {},
		"rating_conflicts_list": {},
		"shoots_list":           {},
		"settings_list":         {},
		// The analysis is stopped first, so that it does not run into the search.
		"analysis_stop":  {},
		"analysis_start": {},
		"similar_find":   {},
		"photos_list":    {line: []string{"--limit", "5"}, args: map[string]any{"limit": 5}},
		"photo_details":  {line: []string{"one.jpg"}, args: map[string]any{"ids": []string{photo}}},
		"photo_view":     {line: []string{"one.jpg", "--to", t.TempDir()}, args: map[string]any{"ids": []string{photo}}},
		"marks_set": {
			line: []string{"one.jpg", "--flag", "picked", "--reason", "sharp"},
			args: map[string]any{"photos": []map[string]any{{"id": photo, "flag": "picked", "reason": "sharp"}}},
		},
		"marks_undo":       {},
		"suggestions_list": {},
		"window_show":      {line: []string{"one.jpg"}, args: map[string]any{"ids": []string{photo}}},
		"requests_status":  {line: []string{"r9"}, args: map[string]any{"request": "r9"}},

		// The requests. Each is put to the person, or refused for a reason.
		"rejects_move_request":   {},
		"similar_move_request":   {},
		"rating_conflict_set":    {},
		"import_request":         {},
		"cloud_download_request": {},
		"install_request":        {},
		"cloud_analysis_request": {},
		"export_request":         {line: []string{"--ids", "one.jpg"}, args: map[string]any{"ids": []string{photo}}},
		"similar_keep_set":       {line: []string{"--id", photo}, args: map[string]any{"id": photo}},
		"people_set":             {line: []string{"--person", "p9", "--hide"}, args: map[string]any{"person": "p9", "hide": true}},
		"people_merge": {
			line: []string{"--person", "p8", "--into", "p9"},
			args: map[string]any{"person": "p8", "into": "p9"},
		},
		"folder_open_request": {line: []string{"--shoot", "nope"}, args: map[string]any{"shoot": "nope"}},
		"setting_change_request": {
			line: []string{"--setting", "exportRAW", "--value", "true"},
			args: map[string]any{"setting": "exportRAW", "value": "true"},
		},
		"settings_show_request": {line: []string{"--section", "general"}, args: map[string]any{"section": "general"}},
	}
	for _, command := range cli.Commands() {
		example, ok := examples[command.Tool]
		require.True(t, ok, "no example for %s", command.Tool)
		params := &mcp.CallToolParams{Name: command.Tool}
		if example.args != nil {
			params.Arguments = example.args
		}
		result, err := session.CallTool(ctx, params)
		require.NoError(t, err, command.Tool)
		if command.Tool == "similar_find" {
			// The search that the tool started gives its turn back first.
			require.Eventually(t, func() bool {
				run, stop, err := a.moves.PrepareSearch(context.Background(), s.folder, similarThreshold)
				if err != nil {
					return false
				}
				stop()
				return errors.Is(run(), context.Canceled)
			}, 10*time.Second, 10*time.Millisecond)
		}
		text, ok := result.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		// A caller has one open request of a kind, and the command asks again.
		a.review.Requests().Close(s.id)
		out, said, code := s.run("", append(append(append([]string{}, command.Words...), example.line...), "--json")...)
		if result.IsError {
			assert.Equal(t, "cullsnap: "+text.Text+"\n", said, command.Tool)
			assert.NotEqual(t, pipe.ExitDone, code, command.Tool)
			continue
		}
		require.Equal(t, pipe.ExitDone, code, "%s: %s", command.Tool, said)
		first, _, _ := strings.Cut(out, "\n")
		// Every request gets an id of its own.
		assert.JSONEq(t, anyRequest.ReplaceAllString(text.Text, `"r"`), anyRequest.ReplaceAllString(first, `"r"`), command.Tool)
	}
}

func TestCommandsThroughThePipe(t *testing.T) {
	a, s := newShell(t)

	out, _, code := s.run("", "help")
	require.Equal(t, pipe.ExitDone, code)
	assert.Contains(t, out, "photos list")
	out, _, code = s.run("", "marks", "set", "--help")
	require.Equal(t, pipe.ExitDone, code)
	assert.Contains(t, out, "--reason")

	out, said, code := s.run("", "photos", "list")
	require.Equal(t, pipe.ExitDone, code, said)
	assert.Contains(t, out, filepath.Join(s.folder, "one.jpg"))

	out, said, code = s.run("one.jpg\n", "photo", "details", "-")
	require.Equal(t, pipe.ExitDone, code, said)
	assert.Contains(t, out, "one.jpg")

	_, said, code = s.run("", "photos", "list", "--nothing")
	assert.Equal(t, pipe.ExitUsage, code)
	assert.Contains(t, said, "--nothing")
	_, _, code = s.run("", "photos", "list", "--folder", t.TempDir())
	assert.Equal(t, pipe.ExitNotConnected, code, "a folder it may not see")

	to := t.TempDir()
	out, said, code = s.run("", "photo", "view", "one.jpg", "--to", to)
	require.Equal(t, pipe.ExitDone, code, said)
	assert.Contains(t, out, ".jpg")
	files, err := os.ReadDir(to)
	require.NoError(t, err)
	require.Len(t, files, 1)
	// With --json standard output holds the answer and nothing else.
	out, said, code = s.run("", "photo", "view", "one.jpg", "--json", "--to", t.TempDir())
	require.Equal(t, pipe.ExitDone, code, said)
	assert.True(t, json.Valid([]byte(out)), out)
	assert.Contains(t, said, ".jpg")
	_, said, code = s.run("", "photo", "view", "one.jpg", "--to", to)
	assert.Equal(t, pipe.ExitFailed, code)
	assert.Contains(t, said, "not replaced")
	_, said, code = s.run("", "photo", "view", "one.jpg")
	assert.Equal(t, pipe.ExitUsage, code)
	assert.Contains(t, said, "--to")

	require.NoError(t, a.programs.manager.Pause(s.id))
	_, _, code = s.run("", "photos", "list")
	assert.Equal(t, pipe.ExitNotRunning, code, "with no connection on, nothing listens")
}

// What a program asks for waits in Activity under the program's name, and goes
// with the program when it is paused.
func TestARequestOfAProgramWaitsForThePerson(t *testing.T) {
	a, s := newShell(t)
	t.Setenv(pipe.Switch, "1")
	ask := func() {
		t.Helper()
		_, said, code := s.run("", "settings-show", "request", "--section", "general", "--reason", "to look")
		require.Equal(t, pipe.ExitDone, code, said)
	}
	ask()
	waiting, err := a.GetAgentRequests()
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	assert.Equal(t, "Test", waiting[0].From)
	assert.Equal(t, "Test asks you to open Settings, General.", waiting[0].Title)
	assert.Equal(t, "to look", waiting[0].Reason)
	made, err := time.Parse(time.RFC3339, waiting[0].Made)
	require.NoError(t, err)
	ends, err := time.Parse(time.RFC3339, waiting[0].Ends)
	require.NoError(t, err)
	assert.Equal(t, review.ProgramRequestLife, ends.Sub(made))

	require.NoError(t, a.PauseConnection(s.id))
	waiting, err = a.GetAgentRequests()
	require.NoError(t, err)
	assert.Empty(t, waiting)
}
