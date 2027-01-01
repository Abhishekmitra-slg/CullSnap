package trace

import (
	"cullsnap/internal/logger"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// begin gives a transaction on a database with the tables of the record, made
// by the same statements as the app's.
func begin(t *testing.T) *sql.Tx {
	t.Helper()
	// Not a file below t.TempDir(): Windows cannot remove one that is still open.
	require.NoError(t, logger.Init(os.DevNull))
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "record.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	for _, query := range []string{
		`CREATE TABLE ai_sources (id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, ref TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '', sends_to TEXT NOT NULL DEFAULT '',
			UNIQUE (kind, ref, name, model, sends_to))`,
		`CREATE TABLE ai_runs (id INTEGER PRIMARY KEY AUTOINCREMENT, source_id INTEGER NOT NULL, kind TEXT NOT NULL,
			dir TEXT NOT NULL DEFAULT '', part_of INTEGER NOT NULL DEFAULT 0, asked_by INTEGER NOT NULL DEFAULT 0,
			ledger_run TEXT NOT NULL DEFAULT '', started_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0,
			outcome TEXT NOT NULL DEFAULT '', photos INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE history_photos (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, gone INTEGER NOT NULL DEFAULT 0)`,
		`CREATE UNIQUE INDEX idx_history_photos_path ON history_photos (path) WHERE gone = 0`,
		`CREATE TABLE photo_history (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, photo_id INTEGER NOT NULL,
			source_id INTEGER NOT NULL, run_id INTEGER NOT NULL DEFAULT 0, action TEXT NOT NULL, value TEXT NOT NULL DEFAULT '',
			was TEXT NOT NULL DEFAULT '', was_source INTEGER NOT NULL DEFAULT 0, was_approved INTEGER NOT NULL DEFAULT 0, answers INTEGER NOT NULL DEFAULT 0)`,
		// The columns that Clear reads of what is kept about assistants.
		`CREATE TABLE agent_suggestions (run_id INTEGER NOT NULL, state TEXT NOT NULL, history_id INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE agent_actions (id INTEGER PRIMARY KEY, run_id INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE agent_turns (run_id INTEGER PRIMARY KEY)`,
	} {
		_, err := db.Exec(query)
		require.NoError(t, err)
	}
	tx, err := db.Begin()
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

// lines returns the values of the history of a photo by the name it has now.
func lines(t *testing.T, tx *sql.Tx, path string) []string {
	t.Helper()
	rows, err := tx.Query(`SELECT h.value FROM photo_history h JOIN history_photos p ON p.id = h.photo_id
		WHERE p.path = ? AND p.gone = 0 ORDER BY h.id`, path)
	require.NoError(t, err)
	defer func() { assert.NoError(t, rows.Close()) }()
	var values []string
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		values = append(values, v)
	}
	require.NoError(t, rows.Err())
	return values
}

func mark(t *testing.T, tx *sql.Tx, path, value string) {
	t.Helper()
	by, err := Person(tx)
	require.NoError(t, err)
	_, err = Record(tx, by, Entry{Path: path, Action: ActionFlag, Value: value})
	require.NoError(t, err)
}

func TestNoOneIsRefused(t *testing.T) {
	tx := begin(t)
	_, err := Record(tx, By{}, Entry{Path: "/a.jpg", Action: ActionFlag})
	assert.ErrorIs(t, err, ErrNoActor)
	assert.ErrorIs(t, EndRun(tx, By{}, OutcomeDone, 0), ErrNoActor)
	assert.ErrorIs(t, Clear(tx, By{}), ErrNoActor)
}

func TestSourcesAndRuns(t *testing.T) {
	tx := begin(t)
	openai := Source{Kind: KindProvider, Ref: "p1", Name: "OpenAI", Model: "m1", SendsTo: "OpenAI"}
	first, err := StartRun(tx, NewRun{Source: openai, Kind: RunDescribe, Dir: "/photos"})
	require.NoError(t, err)
	second, err := StartRun(tx, NewRun{Source: openai, Kind: RunRank, PartOf: first.Run()})
	require.NoError(t, err)
	assert.Equal(t, first.Source(), second.Source(), "one source, one row")
	assert.NotEqual(t, first.Run(), second.Run())

	openai.Model = "m2"
	third, err := StartRun(tx, NewRun{Source: openai, Kind: RunDescribe})
	require.NoError(t, err)
	assert.NotEqual(t, first.Source(), third.Source(), "a new model is a new source")

	require.NoError(t, EndRun(tx, first, OutcomePartial, 3))
	var outcome string
	var photos int
	require.NoError(t, tx.QueryRow(`SELECT outcome, photos FROM ai_runs WHERE id = ?`, first.Run()).Scan(&outcome, &photos))
	assert.Equal(t, "partial", outcome)
	assert.Equal(t, 3, photos)

	person, err := Person(tx)
	require.NoError(t, err)
	assert.Error(t, EndRun(tx, person, OutcomeDone, 0))
	_, err = StartRun(tx, NewRun{Source: Source{Kind: "nobody"}, Kind: RunScore})
	assert.Error(t, err)
	_, err = Record(tx, person, Entry{Path: "/a.jpg", Action: "painted"})
	assert.Error(t, err)
}

func TestRename(t *testing.T) {
	tx := begin(t)
	mark(t, tx, "/a.jpg", "pick")
	mark(t, tx, "/b.jpg", "reject")
	require.NoError(t, Rename(tx, "/a.jpg", "/b.jpg", time.Time{}))
	assert.Equal(t, []string{"pick"}, lines(t, tx, "/b.jpg"), "the other file's history is not mixed in")
	assert.Empty(t, lines(t, tx, "/a.jpg"))
	require.NoError(t, Rename(tx, "/unknown.jpg", "/b.jpg", time.Time{}))
	assert.Empty(t, lines(t, tx, "/b.jpg"), "another file has the name now")
}

func TestLaterLinesStayOrFollow(t *testing.T) {
	tx := begin(t)
	mark(t, tx, "/a.jpg", "pick")
	between := time.Now()
	time.Sleep(5 * time.Millisecond)
	mark(t, tx, "/a.jpg", "reject")

	require.NoError(t, Rename(tx, "/a.jpg", "/moved.jpg", between))
	assert.Equal(t, []string{"pick"}, lines(t, tx, "/moved.jpg"))
	assert.Equal(t, []string{"reject"}, lines(t, tx, "/a.jpg"))

	require.NoError(t, Carry(tx, "/a.jpg", "/moved.jpg", between))
	assert.Equal(t, []string{"pick", "reject"}, lines(t, tx, "/moved.jpg"))
	assert.Empty(t, lines(t, tx, "/a.jpg"))
}

func TestMoveFolder(t *testing.T) {
	tx := begin(t)
	from := filepath.FromSlash("/fotós/old")
	to := filepath.FromSlash("/fotós/new")
	_, err := StartRun(tx, NewRun{Source: Source{Kind: KindOwn}, Kind: RunScore, Dir: from})
	require.NoError(t, err)
	mark(t, tx, filepath.Join(from, "a.jpg"), "pick")
	mark(t, tx, filepath.Join(to, "a.jpg"), "reject")
	mark(t, tx, from+"er.jpg", "none")

	require.NoError(t, MoveFolder(tx, from, to))
	assert.Equal(t, []string{"pick"}, lines(t, tx, filepath.Join(to, "a.jpg")))
	assert.Equal(t, []string{"none"}, lines(t, tx, from+"er.jpg"), "a neighbour keeps its name")
	var dir string
	require.NoError(t, tx.QueryRow(`SELECT dir FROM ai_runs`).Scan(&dir))
	assert.Equal(t, to, dir)
}

func TestPrune(t *testing.T) {
	tx := begin(t)
	old := maxLines
	maxLines = 2
	t.Cleanup(func() { maxLines = old })
	mark(t, tx, "/old.jpg", "pick")
	mark(t, tx, "/b.jpg", "pick")
	mark(t, tx, "/b.jpg", "reject")
	require.NoError(t, Prune(tx))
	assert.Equal(t, []string{"pick", "reject"}, lines(t, tx, "/b.jpg"))
	var photos int
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*) FROM history_photos`).Scan(&photos))
	assert.Equal(t, 1, photos)
}

func TestClear(t *testing.T) {
	tx := begin(t)
	_, err := StartRun(tx, NewRun{Source: Source{Kind: KindProvider}, Kind: RunDescribe, Dir: "/photos", LedgerRun: "r1"})
	require.NoError(t, err)
	over, err := StartRun(tx, NewRun{Source: Source{Kind: KindOwn}, Kind: RunScore, Dir: "/photos"})
	require.NoError(t, err)
	require.NoError(t, EndRun(tx, over, OutcomeDone, 1))
	waiting, err := StartRun(tx, NewRun{Source: Source{Kind: KindAssistant}, Kind: RunTurn, Dir: "/shoot"})
	require.NoError(t, err)
	require.NoError(t, EndRun(tx, waiting, OutcomeDone, 1))
	_, err = tx.Exec(`INSERT INTO agent_suggestions (run_id, state, history_id) VALUES (?, 'open', 7), (?, 'applied', 8)`,
		waiting.Run(), waiting.Run())
	require.NoError(t, err)
	mark(t, tx, "/a.jpg", "pick")

	person, err := Person(tx)
	require.NoError(t, err)
	require.NoError(t, Clear(tx, person))

	var left, runs int
	var action, dirs string
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*), MAX(action) FROM photo_history`).Scan(&left, &action))
	assert.Equal(t, 1, left)
	assert.Equal(t, string(ActionRecordCleared), action)
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*), GROUP_CONCAT(dir, '') FROM ai_runs`).Scan(&runs, &dirs))
	assert.Equal(t, 2, runs, "the run that money was spent in and the one with a waiting suggestion stay")
	assert.Equal(t, "/shoot", dirs, "only the waiting suggestion keeps its folder")
	var rows, lineKept int
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*), MAX(history_id) FROM agent_suggestions`).Scan(&rows, &lineKept))
	assert.Equal(t, 1, rows)
	assert.Zero(t, lineKept)
}
