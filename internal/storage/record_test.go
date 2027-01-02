package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"database/sql"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	recordPhoto  = "/shoot/a.jpg"
	recordOther  = "/shoot/b.jpg"
	recordFolder = "/shoot"
)

// resultTables hold what the record is about.
var resultTables = []string{
	"ai_scores", "face_detections", "face_clusters", "vlm_scores", "vlm_rankings",
	"vlm_ranking_groups", "selections", "rejected", "ratings", "exported", "similar_groups",
}

// writeCase is a method that changes a result, and the lines it must write.
type writeCase struct {
	call func(t *testing.T, s *SQLiteStore, by trace.By) error
	want []string // actions of the lines, sorted
}

func recordRankingRow() VLMRankingGroupRow {
	return VLMRankingGroupRow{
		FolderPath: recordFolder, GroupLabel: "Mia", PhotoCount: 2, ModelName: "model",
		Rankings: []VLMRankingRow{{PhotoPath: recordPhoto, Rank: 2}, {PhotoPath: recordOther, Rank: 1}},
	}
}

func recordDescription(path string) VLMScoreRow {
	return VLMScoreRow{PhotoPath: path, FolderPath: recordFolder, Aesthetic: 7, Composition: 8, Backend: "llamacpp", ModelName: "model"}
}

// seedResults gives two photos one result of every kind.
func seedResults(t *testing.T, s *SQLiteStore) (cluster, other int64) {
	t.Helper()
	by := actor(s)
	var err error
	cluster, err = s.SaveFaceCluster(by, &FaceCluster{FolderPath: recordFolder, Label: "Mia", PhotoCount: 2})
	require.NoError(t, err)
	other, err = s.SaveFaceCluster(by, &FaceCluster{FolderPath: recordFolder, Label: "Ben", PhotoCount: 1})
	require.NoError(t, err)
	for _, path := range []string{recordPhoto, recordOther} {
		require.NoError(t, s.SaveAIScore(by, &AIScore{PhotoPath: path, OverallScore: 0.5, SharpnessScore: 0.5, FaceCount: 1}))
		require.NoError(t, s.ReplaceFaceDetections(by, path, []FaceDetection{{PhotoPath: path, ClusterID: &cluster}}, 0))
		require.NoError(t, s.SaveVLMScore(by, recordDescription(path)))
		require.NoError(t, s.SaveRating(by, path, 2))
		require.NoError(t, s.SetFlags(by, []string{path}, recordFolder, FlagPick))
	}
	require.NoError(t, s.SaveVLMRanking(by, recordRankingRow()))
	require.NoError(t, s.ReplaceSimilarGroups(recordFolder, []SimilarFile{
		{Group: 1, Path: recordPhoto, Keep: true},
		{Group: 1, Path: recordOther},
	}))
	return cluster, other
}

func writeCases(cluster, other int64) map[string]writeCase {
	return map[string]writeCase{
		"SaveAIScore": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SaveAIScore(by, &AIScore{PhotoPath: recordPhoto, SharpnessScore: 0.9})
		}, []string{"scored"}},
		"ReplaceFaceDetections": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.ReplaceFaceDetections(by, recordPhoto, nil, 0)
		}, []string{"faces"}},
		"SaveFaceDetection": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			_, err := s.SaveFaceDetection(by, &FaceDetection{PhotoPath: recordPhoto})
			return err
		}, []string{"faces"}},
		"SaveFaceCluster": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			_, err := s.SaveFaceCluster(by, &FaceCluster{FolderPath: recordFolder, Label: "Zoe"})
			return err
		}, []string{"people"}},
		"ReplaceFaceClusters": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.ReplaceFaceClusters(by, recordFolder, []PersonFaces{{FaceCluster: FaceCluster{Label: "Zoe"}}})
		}, []string{"people"}},
		"RenameFaceCluster": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.RenameFaceCluster(by, cluster, "Mia B")
		}, []string{"people"}},
		"UndoFaceMerge": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			if _, err := s.SaveFaceDetection(by, &FaceDetection{PhotoPath: recordOther, ClusterID: &other}); err != nil {
				return err
			}
			if err := s.MergeFaceClusters(by, other, cluster); err != nil {
				return err
			}
			_, err := s.UndoFaceMerge(by, cluster)
			return err
		}, []string{"faces", "people", "people"}},
		"MergeFaceClusters": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.MergeFaceClusters(by, other, cluster)
		}, []string{"people"}},
		"HideFaceCluster": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.HideFaceCluster(by, cluster, true)
		}, []string{"people"}},
		"DeleteFacesForFolder": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.DeleteFacesForFolder(by, recordFolder)
		}, []string{"cleared", "cleared"}},
		"OutdateAIData": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.OutdateAIData(by, recordFolder, true, LocalDescriptions{Backends: []string{"llamacpp"}, Models: []string{"model"}})
		}, slices.Repeat([]string{"cleared"}, 6)},
		"SaveVLMScore": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SaveVLMScore(by, recordDescription(recordPhoto))
		}, []string{"described"}},
		"CopyVLMScore": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.CopyVLMScore(by, recordOther, recordDescription(recordPhoto))
		}, []string{"described"}},
		"DeleteVLMDataForPhoto": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.DeleteVLMDataForPhoto(by, recordPhoto, trace.WhyAsked)
		}, slices.Repeat([]string{"cleared"}, 3)},
		"DeleteAIDataForPhoto": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.DeleteAIDataForPhoto(by, recordPhoto, trace.WhyPhotoGone)
		}, slices.Repeat([]string{"cleared"}, 5)},
		"DeleteVLMDataForFolder": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.DeleteVLMDataForFolder(by, recordFolder)
		}, slices.Repeat([]string{"cleared"}, 4)},
		"ClearAllVLMData": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.ClearAllVLMData(by)
		}, slices.Repeat([]string{"cleared"}, 4)},
		"SaveVLMRanking": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SaveVLMRanking(by, recordRankingRow())
		}, []string{"ranked", "ranked"}},
		"DeleteVLMRanking": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.DeleteVLMRanking(by, recordFolder, "Mia")
		}, []string{"cleared", "cleared"}},
		"SetFlags": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SetFlags(by, []string{recordPhoto}, recordFolder, FlagReject)
		}, []string{"flag"}},
		"ChangeMarks": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			_, err := s.ChangeMarks(by, recordFolder, []MarkChange{{
				Path: recordPhoto, SetFlag: true, FlagFrom: "pick", FlagTo: "none", SetStars: true, StarsFrom: 2, StarsTo: 5,
			}})
			return err
		}, []string{"flag", "stars"}},
		"SaveRatings": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SaveRatings(by, []string{recordPhoto, recordOther}, 0)
		}, []string{"stars", "stars"}},
		// Its own maker is the file, whoever calls.
		"TakeRating": {func(_ *testing.T, s *SQLiteStore, _ trace.By) error {
			_, err := s.TakeRating(recordPhoto, 2, 4)
			return err
		}, []string{"stars"}},
		"MarkExported": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.MarkExported(by, recordPhoto, "/exports")
		}, []string{"exported"}},
		"SetSimilarKeep": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.SetSimilarKeep(by, recordFolder, map[string]bool{recordOther: true, recordPhoto: true})
		}, []string{"keep"}},
		"ClearMarks": {func(_ *testing.T, s *SQLiteStore, by trace.By) error {
			return s.ClearMarks(by, recordPhoto, time.Now().Add(time.Hour).UnixNano())
		}, []string{"cleared", "cleared"}},
	}
}

// unrecorded are the functions that write to a result table and no line, each
// with the reason.
var unrecorded = map[string]string{
	"flagStatements":            "returns the statements that writeFlag runs",
	"clearDanglingFaceLinks":    "repairs a link that an older version left, not a result",
	"AddDescribeFailures":       "not a result",
	"ResetDescribeFailures":     "not a result",
	"insertFaceDetection":       "part of the two methods that write faces",
	"writeFlag":                 "part of the methods that write the line of a flag",
	"writeRating":               "part of the methods that write the line of stars",
	"saveVLMScore":              "the body of SaveVLMScore and CopyVLMScore",
	"deleteVLMDataForFolderTx":  "the body of DeleteVLMDataForFolder",
	"deleteVLMDataForPhotoTx":   "the body of DeleteVLMDataForPhoto",
	"deleteVLMRankingTx":        "its callers write the line, or replace the ranking",
	"MarkAIScoresOutdated":      "not a result: only asks for a new analysis",
	"MarkDescriptionsToReplace": "not a result: only asks for a new description",
	"KeepVLMRanking":            "changes only what a ranking was asked with",
	"ReplaceSimilarGroups":      "not a result: what a search found",
	"forgetSimilarGroups":       "not a result: what a search found",
	"MovePhotoData":             "follows a new name, changes no value",
	"CarryMarks":                "follows a file that came back, changes no value",
	"MoveFolder":                "follows a folder, changes no value",
	"ReplaceFolder":             "follows a folder, changes no value",
	"Commit":                    "follows imported files to their folder",
}

var writeStatement = regexp.MustCompile(`(?is)(INSERT(\s+OR\s+\w+)?\s+INTO|UPDATE(\s+OR\s+\w+)?|DELETE\s+FROM)\s+(` +
	strings.Join(resultTables, "|") + `|%s|')`)

// writes reports whether n holds a statement that changes a result table, or the
// name of a package value that holds one.
func writes(t *testing.T, n ast.Node, values map[string]bool) bool {
	t.Helper()
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			text, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			found = found || writeStatement.MatchString(text)
		}
		if ident, ok := n.(*ast.Ident); ok && values[ident.Name] {
			found = true
		}
		return true
	})
	return found
}

// functionsThatWrite finds every function of this package with a statement
// that changes a result table, named or put in at run time.
func functionsThatWrite(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var parsed []*ast.File
	for _, file := range files {
		// Upgrade steps change the shape of old data, not who made it.
		if strings.HasSuffix(file, "_test.go") || file == "upgrade_steps.go" {
			continue
		}
		source, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		parsed = append(parsed, source)
	}
	values := map[string]bool{}
	for _, file := range parsed {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				if value, ok := spec.(*ast.ValueSpec); ok && writes(t, value, nil) {
					for _, name := range value.Names {
						values[name.Name] = true
					}
				}
			}
		}
	}
	require.Contains(t, values, "markScoresOutdatedQuery", "statements outside functions are found")
	var names []string
	for _, file := range parsed {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && writes(t, fn, values) {
				names = append(names, fn.Name.Name)
			}
		}
	}
	return names
}

func TestNoWriteWithoutTheRecord(t *testing.T) {
	cases := writeCases(0, 0)
	found := functionsThatWrite(t)
	require.Contains(t, found, "SetSimilarKeep", "the search for statements works")
	for _, name := range found {
		_, recorded := cases[name]
		_, excused := unrecorded[name]
		assert.True(t, recorded || excused, "%s writes a result: add it to writeCases or say why not in unrecorded", name)
	}
}

// snapshot is everything the result tables hold.
func snapshot(t *testing.T, s *SQLiteStore) map[string][]string {
	t.Helper()
	all := map[string][]string{}
	for _, table := range resultTables {
		rows, err := s.db.Query(`SELECT * FROM ` + table)
		require.NoError(t, err)
		columns, err := rows.Columns()
		require.NoError(t, err)
		for rows.Next() {
			values := make([]any, len(columns))
			into := make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			require.NoError(t, rows.Scan(into...))
			all[table] = append(all[table], fmt.Sprint(values))
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		slices.Sort(all[table])
	}
	return all
}

type line struct {
	Path, Action, Value, Was string
	Kind, WasKind            string
}

// history returns the lines after the one with id after, oldest first.
func history(t *testing.T, s *SQLiteStore, after int64) []line {
	t.Helper()
	rows, err := s.db.Query(`SELECT COALESCE(p.path, ''), h.action, h.value, h.was, a.kind, COALESCE(w.kind, '')
		FROM photo_history h JOIN ai_sources a ON a.id = h.source_id
		LEFT JOIN ai_sources w ON w.id = h.was_source
		LEFT JOIN history_photos p ON p.id = h.photo_id WHERE h.id > ? ORDER BY h.id`, after)
	require.NoError(t, err)
	var lines []line
	for rows.Next() {
		var l line
		require.NoError(t, rows.Scan(&l.Path, &l.Action, &l.Value, &l.Was, &l.Kind, &l.WasKind))
		lines = append(lines, l)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	return lines
}

func lastLine(t *testing.T, s *SQLiteStore) int64 {
	t.Helper()
	var id int64
	require.NoError(t, s.db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM photo_history`).Scan(&id))
	return id
}

func TestEveryWriteIsRecordedOrNotDone(t *testing.T) {
	for name := range writeCases(0, 0) {
		t.Run(name, func(t *testing.T) {
			store := newTestStore(t)
			cluster, other := seedResults(t, store)
			c := writeCases(cluster, other)[name]
			before := snapshot(t, store)
			last := lastLine(t, store)

			if name != "TakeRating" {
				require.ErrorIs(t, c.call(t, store, trace.By{}), trace.ErrNoActor)
				assert.Equal(t, before, snapshot(t, store))
			}

			_, err := store.db.Exec(`CREATE TRIGGER no_history BEFORE INSERT ON photo_history
				BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
			require.NoError(t, err)
			require.Error(t, c.call(t, store, actor(store)))
			assert.Equal(t, before, snapshot(t, store), "the result changed without its line")
			_, err = store.db.Exec(`DROP TRIGGER no_history`)
			require.NoError(t, err)

			require.NoError(t, c.call(t, store, actor(store)))
			var actions []string
			for _, l := range history(t, store, last) {
				actions = append(actions, l.Action)
			}
			slices.Sort(actions)
			assert.Equal(t, c.want, actions)
		})
	}
}

func TestAMoveIsRecordedWithItsJournal(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	_, err := store.RecordMove(trace.By{}, MoveReject, 1, recordFolder, recordPhoto, "/shoot/rejects/a.jpg", 1)
	require.ErrorIs(t, err, trace.ErrNoActor)

	first, err := store.RecordMove(by, MoveReject, 1, recordFolder, recordPhoto, "/shoot/rejects/a.jpg", 1)
	require.NoError(t, err)
	second, err := store.RecordMove(by, MoveDuplicate, 2, recordFolder, recordOther, "/shoot/duplicates/b.jpg", 1)
	require.NoError(t, err)
	require.ErrorIs(t, store.EndMove(trace.By{}, first, MovedBack, ""), trace.ErrNoActor)
	require.Error(t, store.EndMove(by, first, 0, ""))
	require.NoError(t, store.EndMove(by, first, MovedBack, ""))
	require.NoError(t, store.EndMove(by, second, NotMoved, ""))
	require.NoError(t, store.EndMove(by, second, NotMoved, ""), "a move that is gone already")

	var got []string
	for _, l := range history(t, store, 0) {
		got = append(got, l.Path+" "+l.Action+" "+l.Value)
	}
	assert.Equal(t, []string{
		recordPhoto + " moved rejects", recordOther + " moved duplicates",
		recordPhoto + " moved_back ", recordOther + " not_moved ",
	}, got)
}

func assistant(t *testing.T, s *SQLiteStore) trace.By {
	t.Helper()
	require.NoError(t, logger.Init(os.DevNull))
	by, err := s.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindAssistant, Name: "Claude"}, Kind: trace.RunTurn, Dir: recordFolder,
	})
	require.NoError(t, err)
	return by
}

// makers returns the kind of who made each mark, "" for before the record.
func makers(t *testing.T, s *SQLiteStore, path string) (flag, stars string) {
	t.Helper()
	require.NoError(t, s.db.QueryRow(`SELECT
		COALESCE((SELECT a.kind FROM ai_sources a WHERE a.id IN
			(SELECT source_id FROM selections WHERE path = ?1 UNION SELECT source_id FROM rejected WHERE path = ?1)), ''),
		COALESCE((SELECT a.kind FROM ai_sources a JOIN ratings r ON r.source_id = a.id WHERE r.path = ?1), '')`,
		path).Scan(&flag, &stars))
	return flag, stars
}

func TestUndoAndRedoKeepTheMaker(t *testing.T) {
	store := newTestStore(t)
	claude, person := assistant(t, store), actor(store)
	require.NoError(t, store.SetFlags(claude, []string{recordPhoto}, recordFolder, FlagPick))
	require.NoError(t, store.SaveRating(claude, recordPhoto, 4))
	require.NoError(t, store.SetFlags(person, []string{recordPhoto}, recordFolder, FlagReject))
	require.NoError(t, store.SaveRating(person, recordPhoto, 1))

	undo := MarkChange{Path: recordPhoto, SetFlag: true, FlagFrom: "reject", FlagTo: "pick", SetStars: true, StarsFrom: 1, StarsTo: 4}
	redo := MarkChange{Path: recordPhoto, SetFlag: true, FlagFrom: "pick", FlagTo: "reject", SetStars: true, StarsFrom: 4, StarsTo: 1}
	for range 2 {
		for _, step := range []struct {
			change MarkChange
			want   string
		}{{undo, "assistant"}, {redo, "person"}} {
			left, err := store.ChangeMarks(person, recordFolder, []MarkChange{step.change})
			require.NoError(t, err)
			require.Empty(t, left)
			flag, stars := makers(t, store, recordPhoto)
			assert.Equal(t, step.want, flag)
			assert.Equal(t, step.want, stars)
		}
	}
}

func TestAMarkThatStaysKeepsItsMakerAndWritesNothing(t *testing.T) {
	store := newTestStore(t)
	claude := assistant(t, store)
	require.NoError(t, store.SetFlags(claude, []string{recordPhoto}, recordFolder, FlagPick))
	require.NoError(t, store.SaveRating(claude, recordPhoto, 3))
	last := lastLine(t, store)

	require.NoError(t, store.SetFlags(actor(store), []string{recordPhoto}, recordFolder, FlagPick))
	require.NoError(t, store.SaveRating(actor(store), recordPhoto, 3))

	assert.Empty(t, history(t, store, last))
	flag, stars := makers(t, store, recordPhoto)
	assert.Equal(t, "assistant", flag)
	assert.Equal(t, "assistant", stars)
}

func TestStarsOfAFileAreByTheFile(t *testing.T) {
	store := newTestStore(t)
	require.NoError(t, store.SaveRating(actor(store), recordPhoto, 2))

	taken, err := store.TakeRating(recordPhoto, 2, 5)
	require.NoError(t, err)
	require.True(t, taken)

	_, stars := makers(t, store, recordPhoto)
	assert.Equal(t, "file", stars)
	lines := history(t, store, 0)
	assert.Equal(t, line{Path: recordPhoto, Action: "stars", Value: "5", Was: "2", Kind: "file", WasKind: "person"}, lines[len(lines)-1])
}

func TestACopiedDescriptionStaysByItsMaker(t *testing.T) {
	store := newTestStore(t)
	require.NoError(t, store.SaveVLMScore(assistant(t, store), recordDescription(recordOther)))
	require.NoError(t, store.CopyVLMScore(actor(store), recordOther, recordDescription(recordPhoto)))

	var kind string
	require.NoError(t, store.db.QueryRow(`SELECT a.kind FROM ai_sources a JOIN vlm_scores v ON v.source_id = a.id
		WHERE v.photo_path = ?`, recordPhoto).Scan(&kind))
	assert.Equal(t, "assistant", kind)
}

// A released version writes with INSERT OR REPLACE and knows no maker, so what
// it writes must not keep the one of what it replaced.
func TestAnOlderVersionsWriteHasNoMaker(t *testing.T) {
	store := newTestStore(t)
	seedResults(t, store)
	_, err := store.db.Exec(`INSERT OR REPLACE INTO ratings (path, rating, updated_at) VALUES (?, 5, ?)`, recordPhoto, time.Now())
	require.NoError(t, err)

	_, stars := makers(t, store, recordPhoto)
	assert.Empty(t, stars)
}

func TestTheRecordFollowsAPhoto(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	require.NoError(t, store.SaveRating(by, recordPhoto, 1))
	require.NoError(t, store.SaveRating(by, recordOther, 2))

	// A rename onto a name that is known: that photo gives the name up.
	require.NoError(t, store.MovePhotoData(recordPhoto, recordOther, time.Time{}))
	require.NoError(t, store.SaveRating(by, recordOther, 3))

	var lines []string
	for _, l := range history(t, store, 0) {
		lines = append(lines, l.Value)
	}
	assert.Equal(t, []string{"1", "2", "3"}, lines)
	var underName int
	require.NoError(t, store.db.QueryRow(`SELECT COUNT(*) FROM photo_history h JOIN history_photos p ON p.id = h.photo_id
		WHERE p.path = ? AND p.gone = 0`, recordOther).Scan(&underName))
	assert.Equal(t, 2, underName)
}

func TestMarksMadeWhileAwayComeBackWithTheirHistory(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	const away = "/shoot/rejects/a.jpg"
	require.NoError(t, store.SaveRating(by, recordPhoto, 1))
	since := time.Now()
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, store.SaveRating(by, away, 4))

	require.NoError(t, store.CarryMarks(away, recordPhoto, recordFolder, since))

	var paths []string
	for _, l := range history(t, store, 0) {
		paths = append(paths, l.Path+" "+l.Value)
	}
	assert.Equal(t, []string{recordPhoto + " 1", recordPhoto + " 4"}, paths)
}

func TestTheRecordHoldsNoTextOfAModel(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	row := recordDescription(recordPhoto)
	row.Explanation, row.Issues, row.SceneType = "MARKER explanation", `["MARKER issue"]`, "MARKER scene"
	require.NoError(t, store.SaveVLMScore(by, row))
	require.NoError(t, store.SaveVLMScore(by, row))
	ranking := recordRankingRow()
	ranking.Explanation, ranking.Rankings[0].Notes = "MARKER ranking", "MARKER notes"
	require.NoError(t, store.SaveVLMRanking(by, ranking))
	require.NoError(t, store.ClearAllVLMData(by))

	for _, table := range []string{"ai_sources", "ai_runs", "history_photos", "photo_history"} {
		rows, err := store.db.Query(`SELECT * FROM ` + table)
		require.NoError(t, err)
		columns, err := rows.Columns()
		require.NoError(t, err)
		for rows.Next() {
			values := make([]sql.NullString, len(columns))
			into := make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			require.NoError(t, rows.Scan(into...))
			assert.NotContains(t, fmt.Sprint(values), "MARKER", table)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
	}
}

func BenchmarkFlagFiveThousandPhotos(b *testing.B) {
	store, err := NewSQLiteStore(filepath.Join(b.TempDir(), "bench.db"))
	require.NoError(b, err)
	defer func() { require.NoError(b, store.Close()) }()
	paths := make([]string, 5000)
	for i := range paths {
		paths[i] = fmt.Sprintf("/shoot/%d.jpg", i)
	}
	by := actor(store)
	flags := []Flag{FlagPick, FlagReject}
	for i := 0; b.Loop(); i++ {
		require.NoError(b, store.SetFlags(by, paths, recordFolder, flags[i%2]))
	}
}

// Undo gives back whether the person had applied the proposal.
func TestUndoKeepsThatAMarkWasApplied(t *testing.T) {
	store := newTestStore(t)
	claude, person := assistant(t, store), actor(store)
	require.NoError(t, store.SaveRating(claude, recordPhoto, 4))
	_, err := store.db.Exec(`UPDATE ratings SET approved = 1`)
	require.NoError(t, err)
	require.NoError(t, store.SaveRating(person, recordPhoto, 1))

	_, err = store.ChangeMarks(person, recordFolder, []MarkChange{{Path: recordPhoto, SetStars: true, StarsFrom: 1, StarsTo: 4}})
	require.NoError(t, err)

	var approved bool
	require.NoError(t, store.db.QueryRow(`SELECT approved FROM ratings WHERE path = ?`, recordPhoto).Scan(&approved))
	assert.True(t, approved)
	_, stars := makers(t, store, recordPhoto)
	assert.Equal(t, "assistant", stars)
}

// Once the record is cleared, nobody knows who a mark that comes back was by.
func TestUndoAfterTheRecordWasClearedNamesNobody(t *testing.T) {
	store := newTestStore(t)
	claude, person := assistant(t, store), actor(store)
	require.NoError(t, store.SaveRating(claude, recordPhoto, 4))
	require.NoError(t, store.SetFlags(claude, []string{recordPhoto}, recordFolder, FlagPick))
	require.NoError(t, store.SaveRating(person, recordPhoto, 1))
	require.NoError(t, store.SetFlags(person, []string{recordPhoto}, recordFolder, FlagNone))
	require.NoError(t, store.inTransaction(func(tx *sql.Tx) error { return trace.Clear(tx, person) }))

	_, err := store.ChangeMarks(person, recordFolder, []MarkChange{{
		Path: recordPhoto, SetFlag: true, FlagFrom: "none", FlagTo: "pick", SetStars: true, StarsFrom: 1, StarsTo: 4,
	}})
	require.NoError(t, err)

	flag, stars := makers(t, store, recordPhoto)
	assert.Empty(t, flag)
	assert.Empty(t, stars)
}

// A rejected photo comes back under another name, because a new file has taken
// its old one. The lines of its move belong to it, not to the new file.
func TestTheLinesOfAMoveFollowARestoredPhoto(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	const restored = "/shoot/a (1).jpg"
	require.NoError(t, store.SaveRating(by, recordPhoto, 1))
	batch := time.Now()
	id, err := store.RecordMove(by, MoveReject, batch.UnixNano(), recordFolder, recordPhoto, "/shoot/rejects/a.jpg", 1)
	require.NoError(t, err)
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, store.SaveRating(by, recordPhoto, 5)) // the new file

	require.NoError(t, store.MovePhotoData(recordPhoto, restored, batch))
	require.NoError(t, store.EndMove(by, id, MovedBack, restored))

	var lines []string
	for _, l := range history(t, store, 0) {
		lines = append(lines, l.Path+" "+l.Action+" "+l.Value)
	}
	assert.Equal(t, []string{
		restored + " stars 1", restored + " moved rejects",
		recordPhoto + " stars 5", restored + " moved_back ",
	}, lines)
}

func TestAPhotoThatIsGoneWasMoved(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	id, err := store.RecordMove(by, MoveReject, 1, recordFolder, recordPhoto, "/shoot/rejects/a.jpg", 1)
	require.NoError(t, err)

	require.NoError(t, store.EndMove(by, id, MovedAndGone, ""))

	lines := history(t, store, 0)
	assert.Equal(t, "missing", lines[len(lines)-1].Action)
}

// A copy was made when its original was, also where that is not known.
func TestACopiedDescriptionKeepsItsDate(t *testing.T) {
	tests := []struct {
		name string
		// older says that the original is from before dates were stored.
		older bool
	}{
		{name: "made now"},
		{name: "from before dates were stored", older: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newTestStore(t)
			require.NoError(t, store.SaveVLMScore(actor(store), recordDescription(recordOther)))
			if tt.older {
				_, err := store.db.Exec(`UPDATE vlm_scores SET scored_at = ''`)
				require.NoError(t, err)
			}
			require.NoError(t, store.CopyVLMScore(actor(store), recordOther, recordDescription(recordPhoto)))

			original, err := store.GetVLMScore(recordOther)
			require.NoError(t, err)
			copied, err := store.GetVLMScore(recordPhoto)
			require.NoError(t, err)
			assert.Equal(t, original.ScoredAt, copied.ScoredAt)
			assert.Equal(t, tt.older, copied.ScoredAt == "")
		})
	}
}
