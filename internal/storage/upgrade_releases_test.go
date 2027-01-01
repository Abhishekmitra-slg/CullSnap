package storage

import (
	"cmp"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The fixtures testdata/release-<tag>.sql hold databases written by the storage
// code of that release. Each release added to what the one before it stored.
type releaseFixture struct {
	tag       string
	ratings   bool
	config    bool
	cloud     bool
	ai        bool // AI scores and people
	subScores bool // sub-scores, scoring_plugins and a link to a missing person
}

var releaseFixtures = []releaseFixture{
	{tag: "v1.0.0"},
	{tag: "v1.0.20", ratings: true},
	{tag: "v1.1.0", ratings: true, config: true},
	{tag: "v2.6.1", ratings: true, config: true, cloud: true},
	{tag: "v2.14.0", ratings: true, config: true, cloud: true, ai: true},
	{tag: "v2.16.4", ratings: true, config: true, cloud: true, ai: true, subScores: true},
}

const (
	releaseFolder  = "/photos/trip"
	releasePhoto   = releaseFolder + "/a.jpg"
	releaseAccent  = releaseFolder + "/café.jpg"
	releaseQuote   = releaseFolder + "/o'neill.jpg"
	releaseNamed   = "Zoë O'Test"
	releaseSession = "session-1"
)

// v2.16.4 statements, copied from that tag's internal/storage.
var releaseV2164Schema = []string{
	`CREATE TABLE IF NOT EXISTS selections (
			path TEXT PRIMARY KEY,
			session_id TEXT,
			selected_at DATETIME
		);`,
	`CREATE TABLE IF NOT EXISTS recents (
			path TEXT PRIMARY KEY,
			accessed_at DATETIME
		);`,
	`CREATE TABLE IF NOT EXISTS exported (
			path TEXT PRIMARY KEY,
			exported_at DATETIME
		);`,
	`CREATE TABLE IF NOT EXISTS ratings (
			path TEXT PRIMARY KEY,
			rating INTEGER DEFAULT 0,
			updated_at DATETIME
		);`,
	`CREATE TABLE IF NOT EXISTS app_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);`,
	`CREATE TABLE IF NOT EXISTS cloud_mirrors (
    provider_id  TEXT NOT NULL,
    album_id     TEXT NOT NULL,
    album_title  TEXT NOT NULL,
    local_path   TEXT NOT NULL,
    synced_at    DATETIME,
    PRIMARY KEY (provider_id, album_id)
);`,
	`CREATE TABLE IF NOT EXISTS cloud_media_meta (
    local_path        TEXT PRIMARY KEY,
    remote_id         TEXT NOT NULL,
    provider_id       TEXT NOT NULL,
    remote_updated_at DATETIME
);`,
	`CREATE TABLE IF NOT EXISTS ai_scores (
    photo_path TEXT PRIMARY KEY,
    overall_score REAL NOT NULL,
    face_count INTEGER NOT NULL DEFAULT 0,
    provider TEXT NOT NULL,
    scored_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);`,
	`CREATE TABLE IF NOT EXISTS face_clusters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    folder_path TEXT NOT NULL,
    label TEXT NOT NULL,
    representative_path TEXT,
    photo_count INTEGER NOT NULL DEFAULT 0,
    hidden INTEGER NOT NULL DEFAULT 0
);`,
	`CREATE TABLE IF NOT EXISTS face_detections (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    photo_path TEXT NOT NULL,
    cluster_id INTEGER,
    bbox_x INTEGER NOT NULL,
    bbox_y INTEGER NOT NULL,
    bbox_w INTEGER NOT NULL,
    bbox_h INTEGER NOT NULL,
    eye_sharpness REAL NOT NULL DEFAULT 0,
    eyes_open INTEGER NOT NULL DEFAULT 0,
    expression REAL NOT NULL DEFAULT 0,
    confidence REAL NOT NULL DEFAULT 0,
    embedding BLOB,
    FOREIGN KEY (cluster_id) REFERENCES face_clusters(id) ON DELETE SET NULL
);`,
	`CREATE INDEX IF NOT EXISTS idx_face_detections_photo ON face_detections(photo_path);`,
	`CREATE INDEX IF NOT EXISTS idx_face_detections_cluster ON face_detections(cluster_id);`,
	`CREATE INDEX IF NOT EXISTS idx_face_clusters_folder ON face_clusters(folder_path);`,
	`CREATE INDEX IF NOT EXISTS idx_ai_scores_score ON ai_scores(overall_score);`,
}

// v2.16.4 runs these at every start and ignores "duplicate column" errors.
var releaseV2164Alters = []string{
	"ALTER TABLE ai_scores ADD COLUMN aesthetic_score REAL NOT NULL DEFAULT 0",
	"ALTER TABLE ai_scores ADD COLUMN sharpness_score REAL NOT NULL DEFAULT 0",
	"ALTER TABLE ai_scores ADD COLUMN best_face_sharpness REAL NOT NULL DEFAULT 0",
	"ALTER TABLE ai_scores ADD COLUMN eye_openness REAL NOT NULL DEFAULT 0",
	"ALTER TABLE face_clusters ADD COLUMN centroid BLOB",
}

const releaseV2164Plugins = `CREATE TABLE IF NOT EXISTS scoring_plugins (
		photo_path TEXT NOT NULL,
		plugin_name TEXT NOT NULL,
		version TEXT,
		scored_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (photo_path, plugin_name)
	)`

const (
	releaseV2164Rating    = `INSERT OR REPLACE INTO ratings (path, rating, updated_at) VALUES (?, ?, ?)`
	releaseV2164Selection = `INSERT OR REPLACE INTO selections (path, session_id, selected_at) VALUES (?, ?, ?)`
	releaseV2164AIScore   = `INSERT OR REPLACE INTO ai_scores
		 (photo_path, overall_score, face_count, provider, scored_at,
		  aesthetic_score, sharpness_score, best_face_sharpness, eye_openness)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	releaseV2164FaceCluster   = `INSERT INTO face_clusters (folder_path, label, representative_path, photo_count, hidden) VALUES (?, ?, ?, ?, 0)`
	releaseV2164FaceDetection = `INSERT INTO face_detections (photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	releaseV2164Config = "INSERT INTO app_config (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value"
)

// writeReleaseDatabase creates the database that a fixture describes.
func writeReleaseDatabase(t *testing.T, tag, path string) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("testdata", "release-"+tag+".sql"))
	require.NoError(t, err)
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	// A checkout on Windows may have turned the line endings into CRLF.
	_, err = db.Exec(strings.ReplaceAll(string(script), "\r\n", "\n"))
	require.NoError(t, err)
}

// releaseQuery returns the one text column of a query.
func releaseQuery(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

type releaseTable struct {
	columns []string
	rows    []string // each row as SQL literals, sorted
}

// releaseContent reads every table. With like set, it reads only the tables and
// columns that like has, so that an upgraded database can be compared with what
// it held before.
func releaseContent(t *testing.T, db *sql.DB, like map[string]releaseTable) map[string]releaseTable {
	t.Helper()
	columns := map[string][]string{}
	if like == nil {
		for _, table := range releaseQuery(t, db, "SELECT name FROM sqlite_master WHERE type = 'table'") {
			columns[table] = releaseQuery(t, db, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
		}
	}
	for table, content := range like {
		columns[table] = content.columns
	}
	out := map[string]releaseTable{}
	for table, names := range columns {
		quoted := make([]string, len(names))
		for i, name := range names {
			quoted[i] = `quote("` + name + `")`
		}
		rows := releaseQuery(t, db, "SELECT "+strings.Join(quoted, " || ', ' || ")+" FROM "+table)
		slices.Sort(rows)
		out[table] = releaseTable{columns: names, rows: rows}
	}
	return out
}

// releaseBackups lists the backups next to the database.
func releaseBackups(t *testing.T, dbPath string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(dbPath))
	require.NoError(t, err)
	var backups []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, filepath.Base(dbPath)+".backup") &&
			!strings.HasSuffix(name, "-wal") && !strings.HasSuffix(name, "-shm") {
			backups = append(backups, filepath.Join(filepath.Dir(dbPath), name))
		}
	}
	return backups
}

func openReleaseStore(t *testing.T, path string) *SQLiteStore {
	t.Helper()
	store, err := NewSQLiteStore(path)
	require.NoError(t, err)
	return store
}

func assertLatestVersion(t *testing.T, store *SQLiteStore) {
	t.Helper()
	var version int
	require.NoError(t, store.db.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, len(upgradeSteps), version, "user_version")
}

// assertReleaseData checks that what the release saved reads back through the store.
func assertReleaseData(t *testing.T, store *SQLiteStore, f releaseFixture) {
	t.Helper()

	selections, err := store.GetSelections(releaseSession)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{releasePhoto: true, releaseAccent: true}, selections)
	selections, err = store.GetSelections("session-2")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{releaseQuote: true}, selections)

	recents, err := store.GetRecents()
	require.NoError(t, err)
	assert.Equal(t, []string{"/photos/o'neill café", releaseFolder}, recents)

	exported, err := store.GetExportedInDirectory(releaseFolder)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{releasePhoto: true, releaseQuote: true}, exported)

	if f.ratings {
		ratings, err := store.GetRatingsInDirectory(releaseFolder)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{releasePhoto: 5, releaseAccent: 3, releaseQuote: 1}, ratings)
	}
	if f.config {
		for key, want := range map[string]string{"sampleSetting": "42", "sampleText": "it's a café"} {
			got, err := store.GetConfig(key)
			require.NoError(t, err)
			assert.Equal(t, want, got, key)
		}
	}
	if f.cloud {
		assertReleaseCloud(t, store)
	}
	if f.ai {
		assertReleaseScores(t, store, f)
		assertReleasePeople(t, store, f)
	}
}

func assertReleaseCloud(t *testing.T, store *SQLiteStore) {
	t.Helper()
	mirror, err := store.GetCloudMirror("google_drive", "album-1")
	require.NoError(t, err)
	assert.Equal(t, "Trip 'café'", mirror.AlbumTitle)
	assert.Equal(t, "/photos/mirror/album-1", mirror.LocalPath)
	assert.False(t, mirror.SyncedAt.IsZero(), "synced_at")

	meta, err := store.GetCloudMediaMeta("/photos/mirror/album-1/a.jpg")
	require.NoError(t, err)
	assert.Equal(t, "remote-1", meta.RemoteID)
	assert.Equal(t, "google_drive", meta.ProviderID)
	assert.True(t, meta.RemoteUpdatedAt.Equal(time.Date(2024, 3, 2, 10, 11, 12, 0, time.UTC)), meta.RemoteUpdatedAt)
}

func assertReleaseScores(t *testing.T, store *SQLiteStore, f releaseFixture) {
	t.Helper()
	want := []AIScore{
		{PhotoPath: releasePhoto, OverallScore: 0.82, FaceCount: 1, Provider: "local"},
		{PhotoPath: releaseAccent, OverallScore: 0.5, Provider: "local"},
		{PhotoPath: releaseQuote, OverallScore: 0.25, FaceCount: 2, Provider: "local"},
	}
	if f.subScores {
		want[0].AestheticScore, want[0].SharpnessScore, want[0].BestFaceSharpness = 0.7, 0.9, 0.75
		want[1].SharpnessScore = 0.5
		want[2].AestheticScore = 0.25
	}
	got, err := store.GetAIScoresForFolder(releaseFolder)
	require.NoError(t, err)
	for i := range got {
		assert.False(t, got[i].ScoredAt.IsZero(), "scored_at")
		got[i].ScoredAt = time.Time{}
	}
	assert.ElementsMatch(t, want, got)
}

func assertReleasePeople(t *testing.T, store *SQLiteStore, f releaseFixture) {
	t.Helper()
	all, err := store.GetAllFaceClusters(releaseFolder)
	require.NoError(t, err)
	slices.SortFunc(all, func(a, b FaceCluster) int { return cmp.Compare(a.ID, b.ID) })
	named := FaceCluster{ID: 1, FolderPath: releaseFolder, Label: releaseNamed, RepresentativePath: releasePhoto, PhotoCount: 2}
	hidden := FaceCluster{ID: 2, FolderPath: releaseFolder, Label: "Person 2", RepresentativePath: releaseQuote, PhotoCount: 1, Hidden: true}
	assert.Equal(t, []FaceCluster{named, hidden}, all)
	visible, err := store.GetFaceClusters(releaseFolder)
	require.NoError(t, err)
	assert.Equal(t, []FaceCluster{named}, visible)

	one, two := int64(1), int64(2)
	want := map[string][]FaceDetection{
		releasePhoto: {{
			ID: 1, PhotoPath: releasePhoto, ClusterID: &one, BboxX: 1, BboxY: 2, BboxW: 30, BboxH: 40,
			EyeSharpness: 0.75, Expression: 0.5, Confidence: 0.99, Embedding: []byte{0, 1, 2, 127, 128, 255},
		}},
		releaseAccent: {{
			ID: 2, PhotoPath: releaseAccent, ClusterID: &one, BboxX: 5, BboxY: 6, BboxW: 7, BboxH: 8,
			Confidence: 0.8, Embedding: []byte{39, 0, 34},
		}},
		releaseQuote: {
			{ID: 3, PhotoPath: releaseQuote, ClusterID: &two, BboxX: 9, BboxY: 10, BboxW: 11, BboxH: 12, Confidence: 0.7, Embedding: []byte{9, 9, 9, 9}},
			{ID: 4, PhotoPath: releaseQuote, BboxX: 13, BboxY: 14, BboxW: 15, BboxH: 16, Confidence: 0.6},
		},
	}
	if f.subScores {
		// This face pointed at a person who does not exist. It is kept without the link.
		want[releasePhoto] = append(want[releasePhoto], FaceDetection{
			ID: 5, PhotoPath: releasePhoto, BboxX: 21, BboxY: 22, BboxW: 23, BboxH: 24,
			Confidence: 0.9, Embedding: []byte{0xDE, 0xAD, 0xBE, 0xEF},
		})
	}
	for photo, faces := range want {
		// No release checked eyes.
		for i := range faces {
			faces[i].EyeBlink = EyeBlinkNotChecked
		}
		got, err := store.GetFaceDetections(photo)
		require.NoError(t, err)
		slices.SortFunc(got, func(a, b FaceDetection) int { return cmp.Compare(a.ID, b.ID) })
		assert.Equal(t, faces, got, photo)
	}
}

func TestReleaseDatabaseUpgrade(t *testing.T) {
	for _, f := range releaseFixtures {
		t.Run(f.tag, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "cullsnap.db")
			writeReleaseDatabase(t, f.tag, path)

			// What the upgrade must preserve: everything, apart from the two repairs.
			// The repairs are made to a second copy of the fixture to compare with.
			original := filepath.Join(dir, "original.db")
			writeReleaseDatabase(t, f.tag, original)
			db, err := sql.Open("sqlite", original)
			require.NoError(t, err)
			defer func() { require.NoError(t, db.Close()) }()
			assert.Equal(t, []string{"0"}, releaseQuery(t, db, "PRAGMA user_version"))
			before := releaseContent(t, db, nil)
			if f.subScores {
				require.Len(t, releaseQuery(t, db, "SELECT id FROM face_detections WHERE cluster_id = 999"), 1)
				require.Len(t, releaseQuery(t, db, "SELECT photo_path FROM scoring_plugins WHERE plugin_name = 'NIMA'"), 2)
				_, err = db.Exec("UPDATE face_detections SET cluster_id = NULL WHERE cluster_id = 999")
				require.NoError(t, err)
				_, err = db.Exec("DELETE FROM scoring_plugins WHERE plugin_name = 'NIMA'")
				require.NoError(t, err)
			}
			repaired := releaseContent(t, db, nil)

			store := openReleaseStore(t, path)
			defer func() { require.NoError(t, store.Close()) }()
			assertLatestVersion(t, store)
			assertReleaseData(t, store, f)
			assert.Equal(t, repaired, releaseContent(t, store.db, repaired), "rows after the upgrade")
			assert.Empty(t, releaseQuery(t, store.db, `SELECT "table" FROM pragma_foreign_key_check`))

			backups := releaseBackups(t, path)
			require.Len(t, backups, 1)
			assert.Regexp(t, `\.backup-v0-\d{8}T\d{6}Z$`, backups[0])
			backup, err := sql.Open("sqlite", backups[0])
			require.NoError(t, err)
			defer func() { require.NoError(t, backup.Close()) }()
			assert.Equal(t, []string{"0"}, releaseQuery(t, backup, "PRAGMA user_version"))
			assert.Equal(t, before, releaseContent(t, backup, nil), "rows in the backup")

			require.NoError(t, store.Close())
			again := openReleaseStore(t, path)
			defer func() { require.NoError(t, again.Close()) }()
			assertLatestVersion(t, again)
			assertReleaseData(t, again, f)
			assert.Equal(t, backups, releaseBackups(t, path), "reopening made another backup")
		})
	}
}

// releaseLayout describes the tables, columns and indexes, ignoring their order.
func releaseLayout(t *testing.T, db *sql.DB) []string {
	t.Helper()
	layout := releaseQuery(t, db, "SELECT type || ' ' || name FROM sqlite_master")
	layout = append(layout, releaseQuery(t, db, `SELECT m.name || '.' || c.name || ' type=' || upper(c.type) ||
		' notnull=' || c."notnull" || ' default=' || quote(c.dflt_value) || ' pk=' || c.pk
		FROM sqlite_master m JOIN pragma_table_info(m.name) c WHERE m.type = 'table'`)...)
	slices.Sort(layout)
	return layout
}

func TestReleaseDatabaseUpgradeMatchesNewLayout(t *testing.T) {
	fresh := openReleaseStore(t, filepath.Join(t.TempDir(), "new.db"))
	defer func() { require.NoError(t, fresh.Close()) }()
	want := releaseLayout(t, fresh.db)

	for _, f := range releaseFixtures {
		t.Run(f.tag, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cullsnap.db")
			writeReleaseDatabase(t, f.tag, path)
			store := openReleaseStore(t, path)
			defer func() { require.NoError(t, store.Close()) }()

			got := releaseLayout(t, store.db)
			assert.Equal(t, want, got)
		})
	}
}

// startReleaseV2164 does to a database what v2.16.4 does at every start.
func startReleaseV2164(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	// v2.16.4 set its pragmas on a single connection.
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA journal_mode = WAL", "PRAGMA foreign_keys = ON", "PRAGMA busy_timeout = 5000"} {
		_, err = db.Exec(pragma)
		require.NoError(t, err, pragma)
	}
	for _, query := range releaseV2164Schema {
		_, err = db.Exec(query)
		require.NoError(t, err, query)
	}
	for _, stmt := range releaseV2164Alters {
		if _, err = db.Exec(stmt); err != nil {
			require.ErrorContains(t, err, "duplicate column", stmt)
		}
	}
	_, err = db.Exec(releaseV2164Plugins)
	require.NoError(t, err)
	return db
}

func TestGoingBackToReleaseV2164(t *testing.T) {
	for _, f := range releaseFixtures {
		t.Run(f.tag, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cullsnap.db")
			writeReleaseDatabase(t, f.tag, path)
			require.NoError(t, openReleaseStore(t, path).Close())

			old := startReleaseV2164(t, path)
			defer func() { require.NoError(t, old.Close()) }()
			exec := func(query string, args ...any) int64 {
				t.Helper()
				result, err := old.Exec(query, args...)
				require.NoError(t, err, query)
				id, err := result.LastInsertId()
				require.NoError(t, err)
				return id
			}
			const folder = "/photos/back"
			const photo = folder + "/b.jpg"
			now := time.Now()
			exec(releaseV2164Rating, photo, 4, now)
			exec(releaseV2164Selection, photo, "session-back", now)
			exec(releaseV2164AIScore, photo, 0.6, 1, "local", now, 0.1, 0.2, 0.3, 0.4)
			person := exec(releaseV2164FaceCluster, folder, "Back again", photo, 1)
			face := exec(releaseV2164FaceDetection, photo, person, 1, 2, 3, 4, 0.5, 1, 0.25, 0.75, []byte{4, 2})
			exec(releaseV2164Config, "sampleSetting", "43")
			require.NoError(t, old.Close())

			store := openReleaseStore(t, path)
			defer func() { require.NoError(t, store.Close()) }()
			assertLatestVersion(t, store)

			ratings, err := store.GetRatingsInDirectory(folder)
			require.NoError(t, err)
			assert.Equal(t, map[string]int{photo: 4}, ratings)
			selections, err := store.GetSelections("session-back")
			require.NoError(t, err)
			assert.Equal(t, map[string]bool{photo: true}, selections)
			score, err := store.GetAIScore(photo)
			require.NoError(t, err)
			require.NotNil(t, score)
			assert.InDelta(t, 0.6, score.OverallScore, 1e-9)
			assert.InDelta(t, 0.2, score.SharpnessScore, 1e-9)
			people, err := store.GetFaceClusters(folder)
			require.NoError(t, err)
			assert.Equal(t, []FaceCluster{{ID: person, FolderPath: folder, Label: "Back again", RepresentativePath: photo, PhotoCount: 1}}, people)
			faces, err := store.GetFaceDetections(photo)
			require.NoError(t, err)
			assert.Equal(t, []FaceDetection{{
				ID: face, PhotoPath: photo, ClusterID: &person, BboxX: 1, BboxY: 2, BboxW: 3, BboxH: 4,
				EyeSharpness: 0.5, Expression: 0.25, Confidence: 0.75, Embedding: []byte{4, 2}, EyeBlink: EyeBlinkNotChecked,
			}}, faces)
			setting, err := store.GetConfig("sampleSetting")
			require.NoError(t, err)
			assert.Equal(t, "43", setting)

			// What was there before going back is still there.
			exported, err := store.GetExportedInDirectory(releaseFolder)
			require.NoError(t, err)
			assert.Len(t, exported, 2)
			if f.ai {
				assertReleasePeople(t, store, f)
			}
			assert.Len(t, releaseBackups(t, path), 1)
		})
	}
}
