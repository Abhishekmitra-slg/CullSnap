package actions_test

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/jobs"
	"cullsnap/internal/permission"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every name and path of the made-up shoot holds this word, so that one search
// finds any of them in an answer.
const secretName = "Zorkmid"

// With a drive letter on Windows, as every folder that is opened there has one.
var shootDir, _ = filepath.Abs(filepath.Join(string(filepath.Separator)+"home", secretName+"-holiday"))

func file(name string) string { return filepath.Join(shootDir, secretName+name) }

// library is a made-up shoot of four shots.
type library struct {
	photos []actions.Photo
	loaded []string
	groups map[string]actions.Group // of a later search; nil for the first
	broken string                   // a file that no picture can be made of
	issues []string                 // of the described photo; nil for the usual one

	started []string // the work that was started, by kind
	stopped []string // the work that was stopped, by kind
	busy    error    // why no work can start
	paid    bool     // a provider is set up

	conflicts []string // files whose stars differ
	crowd     int      // faces beyond the two of the first shot
}

func newLibrary() *library {
	photo := func(minute int, name string, more ...string) actions.Photo {
		p := actions.Photo{Shown: file(name), Files: []string{file(name)}, TakenAt: fmt.Sprintf("2026-07-01T10:%02d:00.000", minute), Size: 1000}
		for _, other := range more {
			p.Files = append(p.Files, file(other))
		}
		return p
	}
	beach, dunes, boat, clip := photo(1, "-beach.jpg", "-beach.raf"), photo(2, "-dunes.jpg"), photo(3, "-boat.jpg"), photo(4, "-clip.mov")
	beach.Picked, beach.Stars, beach.Width, beach.Height = true, 4, 6000, 4000
	dunes.Rejected = true
	boat.Exported, boat.Stars, boat.DateFromFile = true, 2, true
	clip.Video = true
	return &library{photos: []actions.Photo{beach, dunes, boat, clip}}
}

func (l *library) Photos(context.Context, string) (actions.Listing, error) {
	return actions.Listing{Photos: l.photos, Unreadable: 1}, nil
}

// The scores of the first shot are stored with its RAW.
func (l *library) Scores(context.Context, string) (map[string]actions.Score, error) {
	return map[string]actions.Score{file("-beach.raf"): {Overall: 0.9, Faces: 2}, file("-dunes.jpg"): {Overall: 0.2}}, nil
}

func (l *library) People(context.Context, string) (map[string][]int, error) {
	return map[string][]int{file("-beach.jpg"): {7, 8}, file("-boat.jpg"): {7}}, nil
}

func (l *library) Groups(context.Context, string) (map[string]actions.Group, error) {
	if l.groups != nil {
		return l.groups, nil
	}
	key := file("-beach.jpg")
	return map[string]actions.Group{file("-beach.jpg"): {Key: key, Keep: true}, file("-dunes.jpg"): {Key: key}}, nil
}

func (l *library) Opinion(_ context.Context, path string) (*actions.Opinion, error) {
	if path != file("-beach.raf") {
		return nil, nil
	}
	issues := l.issues
	if issues == nil {
		issues = []string{"glare"}
	}
	return &actions.Opinion{
		Overall: 0.9, Sharpness: 0.8, Face: 0.7, Faces: 2, EyesClosed: 1,
		Scene: "beach", Description: "Two people\x00 on sand.", Issues: issues,
	}, nil
}

func (l *library) Exposure(context.Context, string) (actions.Taken, error) {
	return actions.Taken{Aperture: "f/2.8", Shutter: "1/200s", ISO: "100"}, nil
}

func (l *library) Picture(_ context.Context, path string) (actions.Picture, error) {
	if path == l.broken {
		return actions.Picture{}, fmt.Errorf("open %s: damaged", path)
	}
	l.loaded = append(l.loaded, path)
	return actions.Picture{JPEG: []byte("jpeg"), Width: 1024, Height: 512}, nil
}

func (l *library) Jobs() []jobs.Job {
	return []jobs.Job{
		{Kind: "analysis", Dir: shootDir, State: "running", Done: 2, Total: 4, Message: secretName, Step: secretName},
		{Kind: "export", Dir: filepath.Join(shootDir, "sub"), State: "done"},
		{Kind: "import", Dir: shootDir + "-other", State: "running"},
		{Kind: "update", State: "running"},
	}
}

func (l *library) Instructions(context.Context) (string, error) { return "Eyes open first.", nil }

func (l *library) CanAnalyze(context.Context) actions.Analyses {
	return actions.Analyses{Scores: true}
}

// Two faces of the first shot, which are stored with its RAW.
func (l *library) Faces(_ context.Context, _, path string) ([]actions.Face, int, error) {
	if path == l.broken {
		return nil, 0, fmt.Errorf("open %s: damaged", path)
	}
	if path != file("-beach.raf") {
		return nil, 0, nil
	}
	picture := actions.Picture{JPEG: []byte("face"), Width: 300, Height: 320}
	faces := []actions.Face{{Picture: picture, Person: 7, Eyes: "closed"}, {Picture: picture}}
	for range l.crowd {
		faces = append(faces, actions.Face{Picture: picture})
	}
	return faces, len(faces), nil
}

func (l *library) Rankings(context.Context, string) ([]actions.Ranking, error) {
	return []actions.Ranking{
		{Person: 7, Files: []string{file("-boat.jpg"), file("-gone.jpg"), file("-beach.raf"), file("-beach.jpg")}},
		{Person: 9, Files: []string{file("-gone.jpg")}},
	}, nil
}

func (l *library) start(kind string) (func() bool, error) {
	if l.busy != nil {
		return nil, l.busy
	}
	l.started = append(l.started, kind)
	running := true
	return func() bool {
		if !running {
			return false
		}
		running = false
		l.stopped = append(l.stopped, kind)
		return true
	}, nil
}

func (l *library) StartAnalysis(context.Context, string) (func() bool, error) {
	return l.start("analysis")
}

func (l *library) Shoots(context.Context) ([]actions.Shoot, error) {
	return []actions.Shoot{{Path: file("-wedding"), Photos: 12, Date: "2026-06-01T10:00:00Z"}}, nil
}

func (l *library) Settings(context.Context) (map[string]string, error) {
	return map[string]string{"exportRAW": "false", "useNativeSips": "true"}, nil
}

func (l *library) RatingConflicts(context.Context, string) ([]string, error) { return l.conflicts, nil }

func (l *library) PaidAnalysisReady(context.Context) (bool, error) { return l.paid, nil }

func (l *library) FindSimilar(context.Context, string) (func() bool, error) { return l.start("search") }

// caller calls the tools of CullSnap's list over a made-up shoot.
type caller struct {
	t     *testing.T
	list  *actions.List
	scope *scope
	lib   *library
}

func newCaller(t *testing.T) *caller {
	t.Helper()
	lib := newLibrary()
	list, err := actions.Default(lib)
	require.NoError(t, err)
	s := newScope()
	s.folder = shootDir
	return &caller{t: t, list: list, scope: s, lib: lib}
}

func (c *caller) call(tool, args string) (map[string]any, actions.Reply, error) {
	c.t.Helper()
	reply, err := c.list.Invoke(context.Background(), c.scope, tool, []byte(args))
	if err != nil {
		return nil, reply, err
	}
	assert.NotContains(c.t, string(reply.JSON), secretName, "%s names a file", tool)
	var answer map[string]any
	require.NoError(c.t, json.Unmarshal(reply.JSON, &answer))
	return answer, reply, nil
}

func (c *caller) ok(tool, args string) map[string]any {
	c.t.Helper()
	answer, _, err := c.call(tool, args)
	require.NoError(c.t, err)
	return answer
}

// ids returns the ids of the rows of a photos_list answer.
func ids(answer map[string]any) []string {
	var all []string
	for _, row := range answer["photos"].([]any) {
		all = append(all, row.(map[string]any)["id"].(string))
	}
	return all
}

func TestShootSummary(t *testing.T) {
	answer := newCaller(t).ok("shoot_summary", "")
	assert.Equal(t, map[string]any{
		"photos": 3.0, "videos": 1.0, "picked": 1.0, "rejected": 1.0, "rated": 2.0, "exported": 1.0, "analyzed": 2.0,
		"first_taken": "2026-07-01T10:01:00.000", "last_taken": "2026-07-01T10:04:00.000", "unreadable": 1.0,
		"analysis_possible": map[string]any{"scores_and_faces": true, "descriptions": false},
	}, answer)
}

func TestPhotosList(t *testing.T) {
	c := newCaller(t)
	all := c.ok("photos_list", "{}")
	require.Equal(t, []string{"p1", "p2", "p3", "p4"}, ids(all))
	assert.Equal(t, map[string]any{
		"id": "p1", "taken": "2026-07-01T10:01:00.000", "flag": "picked", "stars": 4.0, "score": 0.9, "faces": 2.0,
		"people": []any{"person1", "person2"}, "group": "group1", "stays_of_group": true,
	}, all["photos"].([]any)[0])

	for args, want := range map[string][]string{
		`{"flag":"picked"}`:                {"p1"},
		`{"flag":"rejected"}`:              {"p2"},
		`{"flag":"unflagged"}`:             {"p3", "p4"},
		`{"min_stars":3}`:                  {"p1"},
		`{"exported":true}`:                {"p3"},
		`{"video":true}`:                   {"p4"},
		`{"person":"person1"}`:             {"p1", "p3"},
		`{"group":"group1"}`:               {"p1", "p2"},
		`{"reverse":true}`:                 {"p4", "p3", "p2", "p1"},
		`{"order":"score","reverse":true}`: {"p1", "p2", "p4", "p3"},
		`{"order":"stars"}`:                {"p2", "p4", "p3", "p1"},
		`{"limit":2,"cursor":"2"}`:         {"p3", "p4"},
		`{"cursor":"9"}`:                   nil,
	} {
		assert.Equal(t, want, ids(c.ok("photos_list", args)), args)
	}

	first := c.ok("photos_list", `{"limit":3}`)
	assert.Equal(t, "3", first["next_cursor"])
	assert.Equal(t, 4.0, first["total"])

	for _, args := range []string{`{"flag":"kept"}`, `{"order":"name"}`, `{"min_stars":6}`, `{"limit":101}`, `{"limit":-1}`, `{"cursor":"x"}`, `{"folder":"/"}`} {
		_, _, err := c.call("photos_list", args)
		assert.Equal(t, actions.CodeInvalid, code(t, err), args)
	}
	for _, args := range []string{`{"person":"person9"}`, `{"group":"p1"}`} {
		_, _, err := c.call("photos_list", args)
		assert.Equal(t, actions.CodeUnknownID, code(t, err), args)
	}
}

func TestPhotoDetails(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	answer := c.ok("photo_details", `{"ids":["p1","p4"]}`)
	rows := answer["photos"].([]any)
	assert.Equal(t, map[string]any{
		"id": "p1", "taken": "2026-07-01T10:01:00.000", "width": 6000.0, "height": 4000.0, "bytes": 1000.0,
		"aperture": "f/2.8", "shutter": "1/200s", "iso": "100", "flag": "picked", "stars": 4.0,
		"ai": map[string]any{
			"overall": 0.9, "sharpness": 0.8, "face_sharpness": 0.7, "faces": 2.0, "faces_with_eyes_maybe_closed": 1.0,
			"untrusted_scene": "beach", "untrusted_text": "Two people on sand.", "untrusted_issues": []any{"glare"},
		},
	}, rows[0])
	assert.NotContains(t, rows[1], "aperture", "a video has no exposure to read")
	assert.NotContains(t, rows[1], "ai")

	for args, want := range map[string]actions.Code{
		`{"ids":[]}`:      actions.CodeInvalid,
		`{"ids":["p99"]}`: actions.CodeUnknownID,
		`{"ids":["p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1","p1"]}`: actions.CodeInvalid,
	} {
		_, _, err := c.call("photo_details", args)
		assert.Equal(t, want, code(t, err), args)
	}

	c.lib.photos = c.lib.photos[1:]
	_, _, err := c.call("photo_details", `{"ids":["p1"]}`)
	assert.Equal(t, actions.CodeUnknownID, code(t, err), "a photo that has left the folder")
}

func TestFacesSwitchedOffHidesPeopleAndFaces(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Faces, Value: permission.Deny}}
	for _, answer := range []map[string]any{c.ok("photos_list", "{}"), c.ok("photo_details", `{"ids":["p1","p3"]}`)} {
		text, err := json.Marshal(answer)
		require.NoError(t, err)
		for _, word := range []string{"people\":", "person1", "faces", "face_"} {
			assert.NotContains(t, string(text), word)
		}
	}
	_, _, err := c.call("photos_list", `{"person":"person1"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestPhotoView(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	answer, reply, err := c.call("photo_view", `{"ids":["p3","p1"]}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"p3", "p1"}, ids(answer))
	assert.Equal(t, []string{file("-boat.jpg"), file("-beach.jpg")}, c.lib.loaded)
	require.Len(t, reply.Images, 2)
	assert.Equal(t, "image/jpeg", reply.Images[0].MIMEType)
	assert.Equal(t, 1024.0, answer["photos"].([]any)[0].(map[string]any)["width"])
	assert.NotContains(t, string(reply.Images[0].Data), secretName)

	for args, want := range map[string]actions.Code{
		`{"ids":["p4"]}`:                     actions.CodeInvalid,
		`{"ids":["p1","p1","p1","p1","p1"]}`: actions.CodeInvalid,
		`{"ids":["` + "/etc/passwd" + `"]}`:  actions.CodeUnknownID,
	} {
		_, _, err := c.call("photo_view", args)
		assert.Equal(t, want, code(t, err), args)
	}

	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Photos, Value: permission.Deny}}
	_, _, err = c.call("photo_view", `{"ids":["p1"]}`)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestJobsAndInstructions(t *testing.T) {
	c := newCaller(t)
	assert.Equal(t, map[string]any{"jobs": []any{
		map[string]any{"kind": "analysis", "state": "running", "done": 2.0, "total": 4.0},
		map[string]any{"kind": "export", "state": "done", "done": 0.0},
	}}, c.ok("jobs_list", ""))
	assert.Equal(t, map[string]any{"instructions": "Eyes open first."}, c.ok("instructions_read", ""))
}

// What the setup sheet says a tool sees is held to by the tags of its answer.
func TestEveryFieldOfAnAnswerHasItsLineOfTheSetupSheet(t *testing.T) {
	var check func(tool string, typ reflect.Type)
	check = func(tool string, typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct {
			return
		}
		for _, field := range reflect.VisibleFields(typ) {
			if !field.IsExported() || field.Anonymous || strings.HasPrefix(field.Tag.Get("json"), "-") {
				continue
			}
			line := field.Tag.Get("sees")
			assert.True(t, slices.Contains(actions.SetupLines(), line), "%s: field %s has no line", tool, field.Name)
			check(tool, field.Type)
		}
	}
	c := newCaller(t)
	ready := 0
	for _, a := range c.list.All() {
		if a.Ready() {
			ready++
			check(a.ToolName(), a.ResultType())
		}
	}
	assert.Equal(t, 35, ready)
}

// A search numbers its groups from the start again, so an id of the search before
// must not come to name the photos of the new one.
func TestAGroupsIDStaysItsOwnAfterAnotherSearch(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	require.Equal(t, []string{"p1", "p2"}, ids(c.ok("photos_list", `{"group":"group1"}`)))
	key := file("-boat.jpg")
	c.lib.groups = map[string]actions.Group{key: {Key: key}, file("-clip.mov"): {Key: key}}

	rows := c.ok("photos_list", "{}")["photos"].([]any)
	assert.Equal(t, "group2", rows[2].(map[string]any)["group"])
	assert.Empty(t, ids(c.ok("photos_list", `{"group":"group1"}`)))
}

func TestFacesAreOffWhilePhotosAre(t *testing.T) {
	c := newCaller(t)
	c.scope.rules = []permission.Rule{{Origin: permission.Connection, CallerID: "c1", Group: permission.Photos, Value: permission.Deny}}
	text, err := json.Marshal(c.ok("photos_list", "{}"))
	require.NoError(t, err)
	assert.NotContains(t, string(text), "person1")
	assert.NotContains(t, string(text), `"faces"`)
	_, _, err = c.call("photos_list", `{"person":"person1"}`)
	assert.Equal(t, actions.CodeRefused, code(t, err))
}

func TestWhatAModelAnswersIsBounded(t *testing.T) {
	c := newCaller(t)
	c.lib.issues = slices.Repeat([]string{"blur"}, 1000)
	c.ok("photos_list", "{}")
	rows := c.ok("photo_details", `{"ids":["p1"]}`)["photos"].([]any)
	assert.Len(t, rows[0].(map[string]any)["ai"].(map[string]any)["untrusted_issues"], 10)
}

func TestPhotoViewNamesThePhotoThatCannotBeRead(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	c.lib.broken = file("-dunes.jpg")
	_, _, err := c.call("photo_view", `{"ids":["p1","p2"]}`)
	assert.Equal(t, actions.CodeFailed, code(t, err))
	assert.ErrorContains(t, err, "p2 can't be read")
	assert.NotContains(t, err.Error(), secretName)
}

func TestReadingStopsWithTheCall(t *testing.T) {
	c := newCaller(t)
	c.ok("photos_list", "{}")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tool := range []string{"photo_details", "photo_view"} {
		_, err := c.list.Invoke(ctx, c.scope, tool, []byte(`{"ids":["p1"]}`))
		require.Error(t, err, tool)
	}
	assert.Empty(t, c.lib.loaded)
}

type namedScope struct{ *scope }

func (namedScope) Names() bool { return true }

func (c *caller) named(tool string, args map[string]any) (string, error) {
	c.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(c.t, err)
	reply, err := c.list.Invoke(context.Background(), namedScope{c.scope}, tool, raw)
	return string(reply.JSON), err
}

// inJSON is a path as an answer holds it.
func inJSON(t *testing.T, path string) string {
	t.Helper()
	written, err := json.Marshal(path)
	require.NoError(t, err)
	return string(written)
}

func TestAProgramOfThePersonsOwnWorksWithPaths(t *testing.T) {
	c := newCaller(t)
	beach := inJSON(t, file("-beach.jpg"))

	list, err := c.named("photos_list", map[string]any{})
	require.NoError(t, err)
	assert.Contains(t, list, `"path":`+beach)

	for _, given := range []string{
		file("-beach.jpg"),
		secretName + "-beach.jpg",
		file("-beach.raf"), // the other file of the pair
		"p1",
	} {
		details, err := c.named("photo_details", map[string]any{"ids": []string{given}})
		require.NoError(t, err, given)
		assert.Contains(t, details, `"id":"p1","path":`+beach, given)
		view, err := c.named("photo_view", map[string]any{"ids": []string{given}})
		require.NoError(t, err, given)
		assert.Contains(t, view, `"id":"p1","path":`+beach, given)
	}

	for _, outside := range []string{
		"nothing.jpg",
		filepath.Join("..", filepath.Base(shootDir)+"-other", secretName+"-beach.jpg"),
		file("-beach.jpg") + "x",
		shootDir,
	} {
		_, err := c.named("photo_view", map[string]any{"ids": []string{outside}})
		var public *actions.Error
		require.ErrorAs(t, err, &public, outside)
		assert.Equal(t, actions.CodeUnknownID, public.Code, outside)
	}
	assert.Len(t, c.lib.loaded, 4, "no picture of what was refused")
}

// Only a program of the person's own is given names, whatever a scope says.
func TestAnAssistantIsGivenNoPaths(t *testing.T) {
	c := newCaller(t)
	c.scope.kind = actions.Session
	list, err := c.named("photos_list", map[string]any{})
	require.NoError(t, err)
	assert.NotContains(t, list, secretName)
	_, err = c.named("photo_details", map[string]any{"ids": []string{file("-beach.jpg")}})
	require.Error(t, err)
}
