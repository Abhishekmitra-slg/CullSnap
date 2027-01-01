package storage

import (
	"cullsnap/internal/imports"
	"cullsnap/internal/trace"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A new column that holds a path has to be moved with the folders, or listed
// here with the reason why it cannot be in a device folder.
func TestEveryPathColumnIsMoved(t *testing.T) {
	excluded := []string{
		"cloud_mirrors.local_path",    // below the cloud folder
		"cloud_media_meta.local_path", // below the cloud folder
		// Followed by trace.MoveFolder: replacing rows, as the list below does,
		// would drop the photo known at the target and orphan its history.
		"history_photos.path",
		"agents.path", // the program of an assistant, not a photo
	}
	store := newMoveStore(t)
	tables := queryStrings(t, store.db, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	var found []string
	for _, table := range tables {
		for _, column := range queryStrings(t, store.db, `SELECT name FROM pragma_table_info('`+table+`')`) {
			if column == "path" || column == "session_id" || strings.HasSuffix(column, "_path") {
				found = append(found, table+"."+column)
			}
		}
	}
	var moved []string
	for _, c := range movedPathColumns {
		moved = append(moved, c.table+"."+c.column)
	}
	for _, column := range found {
		if !slices.Contains(moved, column) && !slices.Contains(excluded, column) {
			t.Errorf("%s holds a path that a folder move would not change", column)
		}
	}
	for _, column := range moved {
		if !slices.Contains(found, column) {
			t.Errorf("%s is in the list but not in the database", column)
		}
	}
}

// Every listed column of every table is filled with plain SQL.
func TestCommitRewritesEveryColumn(t *testing.T) {
	store := newMoveStore(t)
	root := t.TempDir()
	source, target := filepath.Join(root, "old", "a_b"), filepath.Join(root, "new", "a_b (2)")
	inside := filepath.Join(source, "sub", "p.jpg")
	others := []string{source + "c", filepath.Join(root, "old", "aXb", "p.jpg"), filepath.Join(root, "old", "A_B", "p.jpg")}
	values := append([]string{source, inside}, others...)
	want := append([]string{target, filepath.Join(target, "sub", "p.jpg")}, others...)

	tables := map[string][]string{}
	for _, c := range movedPathColumns {
		tables[c.table] = append(tables[c.table], c.column)
	}
	for table, columns := range tables {
		for _, value := range values {
			insert := `INSERT INTO ` + table + ` (` + strings.Join(columns, ",")
			args := []any{}
			for range columns {
				args = append(args, value)
			}
			// Columns that must have a value get any.
			for _, column := range queryStrings(t, store.db,
				`SELECT name FROM pragma_table_info('`+table+`') WHERE "notnull" AND dflt_value IS NULL AND name <> 'id'`) {
				if !slices.Contains(columns, column) {
					insert += "," + column
					args = append(args, 1)
				}
			}
			insert += `) VALUES (?` + strings.Repeat(",?", len(args)-1) + `)`
			if _, err := store.db.Exec(insert, args...); err != nil {
				t.Fatalf("%s: %v", insert, err)
			}
		}
	}

	id, err := store.Plan(source, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(id); err != nil {
		t.Fatal(err)
	}
	slices.Sort(want)
	for _, c := range movedPathColumns {
		got := queryStrings(t, store.db, `SELECT `+c.column+` FROM `+c.table)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s.%s = %q, want %q", c.table, c.column, got, want)
		}
	}
	moves, err := store.Pending()
	if err != nil || len(moves) != 1 || moves[0].State != imports.StateRecorded {
		t.Errorf("Pending = %+v, %v", moves, err)
	}
	if err := store.Commit(id); err == nil {
		t.Error("a move was committed twice")
	}
}

func TestCommitIsAllOrNothingAndRestoresTheConnection(t *testing.T) {
	store := newMoveStore(t)
	store.db.SetMaxOpenConns(1) // so that the next query gets the same connection
	root := t.TempDir()
	source, target := filepath.Join(root, "old"), filepath.Join(root, "new")
	if err := store.SaveRating(actor(store), filepath.Join(source, "p.jpg"), 3); err != nil {
		t.Fatal(err)
	}
	id, err := store.Plan(source, target)
	if err != nil {
		t.Fatal(err)
	}
	// The last table is missing, so the statement for it fails.
	if _, err := store.db.Exec(`DROP TABLE duplicate_moves`); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(id); err == nil {
		t.Fatal("Commit succeeded")
	}
	ratings, err := store.GetRatingsInDirectory(source)
	if err != nil || len(ratings) != 1 {
		t.Errorf("ratings = %v, %v; want them unchanged", ratings, err)
	}
	if got := queryStrings(t, store.db, `PRAGMA synchronous`); !slices.Equal(got, []string{"1"}) {
		t.Errorf("synchronous = %v, want NORMAL again", got)
	}
	if got := queryStrings(t, store.db, `PRAGMA fullfsync`); !slices.Equal(got, []string{"0"}) {
		t.Errorf("fullfsync = %v, want off again", got)
	}
}

func newMoveStore(t *testing.T) *SQLiteStore {
	t.Helper()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "moves.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func queryStrings(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return values
}

// The record of who did what follows a photo into the folder it moves to, and
// is not a reason to keep the old folder.
func TestCommitMovesTheRecord(t *testing.T) {
	store := newMoveStore(t)
	root := t.TempDir()
	source, target := filepath.Join(root, "old"), filepath.Join(root, "new")
	tx, err := store.db.Begin()
	require.NoError(t, err)
	person, err := trace.Person(tx)
	require.NoError(t, err)
	_, err = trace.Record(tx, person, trace.Entry{Path: filepath.Join(source, "p.jpg"), Action: trace.ActionFlag})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())

	used, err := store.Mentions(source)
	require.NoError(t, err)
	assert.False(t, used)

	id, err := store.Plan(source, target)
	require.NoError(t, err)
	require.NoError(t, store.Commit(id))
	assert.Equal(t, []string{filepath.Join(target, "p.jpg")}, queryStrings(t, store.db, `SELECT path FROM history_photos`))
}
