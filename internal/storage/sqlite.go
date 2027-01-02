package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db *sql.DB
	mu sync.RWMutex
}

// dirLikePattern returns the LIKE pattern matching every path inside dirPath.
// Paths are stored exactly as the OS reports them, so the separator has to
// follow the directory's own style: a fixed "/" never matches on Windows.
func dirLikePattern(dirPath string) string {
	if runtime.GOOS == "windows" && strings.Contains(dirPath, `\`) {
		return strings.TrimSuffix(dirPath, `\`) + `\%`
	}
	return strings.TrimSuffix(dirPath, "/") + "/%"
}

// maxOpenConns caps the connection pool. SQLite supports one writer at a time,
// so a small pool is enough.
const maxOpenConns = 4

// connectionParams are part of the data source name because most SQLite settings
// belong to a connection, not to the database file. The pool opens and replaces
// connections on its own, and the driver applies these to every one of them.
//
// busy_timeout makes a connection wait for a lock instead of failing with
// "database is locked". _txlock=immediate takes the write lock when a transaction
// begins: every transaction here writes, and one that starts by reading would
// otherwise fail at once, without waiting, if another writer got in first.
const connectionParams = "?_txlock=immediate" +
	"&_pragma=busy_timeout(5000)" +
	"&_pragma=foreign_keys(1)" +
	"&_pragma=journal_mode(WAL)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_pragma=cache_size(-64000)" +
	"&_pragma=temp_store(MEMORY)"

// NewSQLiteStore opens the database at dbPath, creating or upgrading it as needed.
func NewSQLiteStore(dbPath string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dbPath+connectionParams)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(2)

	if err := upgradeDatabase(db, dbPath, upgradeSteps); err != nil {
		return nil, errors.Join(err, db.Close())
	}

	store := &SQLiteStore{db: db}
	store.repair()

	return store, nil
}

// repair fixes data on every open, not once as an upgrade step: an older version
// of the app may have written to the file since the last time. The app works
// without these repairs, so a failure, such as a damaged table, must not keep the
// user from their photos.
func (s *SQLiteStore) repair() {
	if err := s.clearDanglingFaceLinks(); err != nil && logger.Log != nil {
		logger.Log.Warn("storage: repair failed", "error", err)
	}
	if err := s.pruneRecord(); err != nil && logger.Log != nil {
		logger.Log.Warn("storage: repair failed", "error", err)
	}
	// NIMA was replaced by VLM, so its scores are stale.
	_, err := s.db.Exec("DELETE FROM scoring_plugins WHERE plugin_name = 'NIMA'")
	if err != nil && logger.Log != nil {
		logger.Log.Warn("storage: failed to remove stale NIMA scores", "error", err)
	}
}

// clearDanglingFaceLinks unlinks faces from people who no longer exist. Earlier
// versions enforced foreign keys on only one connection of the pool, so deleting
// a person could leave such links behind. The faces themselves are kept.
func (s *SQLiteStore) clearDanglingFaceLinks() error {
	result, err := s.db.Exec(`UPDATE face_detections SET cluster_id = NULL
		WHERE cluster_id IS NOT NULL AND cluster_id NOT IN (SELECT id FROM face_clusters)`)
	if err != nil {
		return fmt.Errorf("failed to clear links to deleted face groups: %w", err)
	}
	cleared, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to count cleared face links: %w", err)
	}
	if cleared > 0 && logger.Log != nil {
		logger.Log.Debug("storage: cleared links to deleted face groups", "faces", cleared)
	}
	return nil
}

// SaveSelection picks a photo or takes the pick back. Either way the photo is no
// longer rejected: a photo is never both.
func (s *SQLiteStore) SaveSelection(by trace.By, path, sessionID string, selected bool) error {
	flag := FlagNone
	if selected {
		flag = FlagPick
	}
	return s.SetFlags(by, []string{path}, sessionID, flag)
}

func (s *SQLiteStore) GetSelections(sessionID string) (map[string]bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query("SELECT path FROM selections WHERE session_id = ?", sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to query selections: %w", err)
	}
	defer func() { _ = rows.Close() }()

	selections := make(map[string]bool)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		selections[path] = true
	}
	return selections, nil
}

func (s *SQLiteStore) AddRecent(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Add or update timestamp
	query := `INSERT OR REPLACE INTO recents (path, accessed_at) VALUES (?, ?)`
	_, err := s.db.Exec(query, path, time.Now().UTC())
	if err != nil {
		return err
	}

	// Keep only top 30
	cleanup := `DELETE FROM recents WHERE path NOT IN (
		SELECT path FROM recents ORDER BY accessed_at DESC, rowid DESC LIMIT 30
	)`
	_, err = s.db.Exec(cleanup)
	return err
}

func (s *SQLiteStore) GetRecents() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// The Windows clock can return the same time twice. Every AddRecent creates a new
	// row, so the row number tells which one is newer.
	rows, err := s.db.Query("SELECT path FROM recents ORDER BY accessed_at DESC, rowid DESC")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

func (s *SQLiteStore) MarkExported(by trace.By, path, destination string) error {
	err := s.record(by, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO exported (path, exported_at) VALUES (?, ?)`, path, time.Now().UTC()); err != nil {
			return err
		}
		_, err := trace.Record(tx, by, trace.Entry{Path: path, Action: trace.ActionExported, Value: destination})
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to record the export of %s: %w", path, err)
	}
	return nil
}

func (s *SQLiteStore) GetExportedInDirectory(dirPath string) (map[string]bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := "SELECT path FROM exported WHERE path LIKE ?"
	rows, err := s.db.Query(query, dirLikePattern(dirPath))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	exported := make(map[string]bool)
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		exported[p] = true
	}
	return exported, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// SaveRating persists a star rating (0-5) for a photo path.
func (s *SQLiteStore) SaveRating(by trace.By, path string, rating int) error {
	return s.SaveRatings(by, []string{path}, rating)
}

// GetRatingsInDirectory returns all ratings for photos in a directory.
func (s *SQLiteStore) GetRatingsInDirectory(dirPath string) (map[string]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := "SELECT path, rating FROM ratings WHERE path LIKE ?"
	rows, err := s.db.Query(query, dirLikePattern(dirPath))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	ratings := make(map[string]int)
	for rows.Next() {
		var p string
		var r int
		if err := rows.Scan(&p, &r); err != nil {
			return nil, err
		}
		ratings[p] = r
	}
	return ratings, nil
}

// GetSQLiteVersion returns the SQLite library version.
func (s *SQLiteStore) GetSQLiteVersion() (string, error) {
	var ver string
	err := s.db.QueryRow("SELECT sqlite_version()").Scan(&ver)
	return ver, err
}

// CloudMirror represents a synced cloud album mapped to a local directory.
type CloudMirror struct {
	ProviderID string
	AlbumID    string
	AlbumTitle string
	LocalPath  string
	SyncedAt   time.Time
}

// CloudMediaMeta holds remote metadata for a locally known media file.
type CloudMediaMeta struct {
	LocalPath       string
	RemoteID        string
	ProviderID      string
	RemoteUpdatedAt time.Time
}

// SaveCloudMirror upserts a cloud mirror record.
func (s *SQLiteStore) SaveCloudMirror(providerID, albumID, albumTitle, localPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	query := `INSERT OR REPLACE INTO cloud_mirrors (provider_id, album_id, album_title, local_path, synced_at)
	          VALUES (?, ?, ?, ?, ?)`
	_, err := s.db.Exec(query, providerID, albumID, albumTitle, localPath, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("failed to save cloud mirror: %w", err)
	}
	return nil
}

// GetCloudMirror retrieves a cloud mirror by provider and album ID.
func (s *SQLiteStore) GetCloudMirror(providerID, albumID string) (CloudMirror, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var m CloudMirror
	query := `SELECT provider_id, album_id, album_title, local_path, synced_at
	          FROM cloud_mirrors WHERE provider_id = ? AND album_id = ?`
	err := s.db.QueryRow(query, providerID, albumID).Scan(
		&m.ProviderID, &m.AlbumID, &m.AlbumTitle, &m.LocalPath, storedTime{&m.SyncedAt},
	)
	if err != nil {
		return CloudMirror{}, fmt.Errorf("failed to get cloud mirror: %w", err)
	}
	return m, nil
}

// ListCloudMirrors returns all stored cloud mirrors.
func (s *SQLiteStore) ListCloudMirrors() ([]CloudMirror, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT provider_id, album_id, album_title, local_path, synced_at FROM cloud_mirrors`)
	if err != nil {
		return nil, fmt.Errorf("failed to list cloud mirrors: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var mirrors []CloudMirror
	for rows.Next() {
		var m CloudMirror
		if err := rows.Scan(&m.ProviderID, &m.AlbumID, &m.AlbumTitle, &m.LocalPath, storedTime{&m.SyncedAt}); err != nil {
			return nil, fmt.Errorf("failed to scan cloud mirror row: %w", err)
		}
		mirrors = append(mirrors, m)
	}
	return mirrors, nil
}

// DeleteCloudMirror removes a cloud mirror record.
func (s *SQLiteStore) DeleteCloudMirror(providerID, albumID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`DELETE FROM cloud_mirrors WHERE provider_id = ? AND album_id = ?`, providerID, albumID)
	if err != nil {
		return fmt.Errorf("failed to delete cloud mirror: %w", err)
	}
	return nil
}

// SaveCloudMediaMeta upserts remote metadata for a local media file.
func (s *SQLiteStore) SaveCloudMediaMeta(localPath, remoteID, providerID string, remoteUpdatedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	query := `INSERT OR REPLACE INTO cloud_media_meta (local_path, remote_id, provider_id, remote_updated_at)
	          VALUES (?, ?, ?, ?)`
	_, err := s.db.Exec(query, localPath, remoteID, providerID, remoteUpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save cloud media meta: %w", err)
	}
	return nil
}

// DeleteCloudMediaMetaByPrefix removes all cloud media metadata entries whose
// local_path starts with the given prefix. Used when deleting an album's cache.
func (s *SQLiteStore) DeleteCloudMediaMetaByPrefix(pathPrefix string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`DELETE FROM cloud_media_meta WHERE local_path LIKE ?`, pathPrefix+"%")
	if err != nil {
		return fmt.Errorf("failed to delete cloud media meta by prefix: %w", err)
	}
	return nil
}

// GetCloudMediaMeta retrieves remote metadata for a local media file.
func (s *SQLiteStore) GetCloudMediaMeta(localPath string) (CloudMediaMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var m CloudMediaMeta
	query := `SELECT local_path, remote_id, provider_id, remote_updated_at
	          FROM cloud_media_meta WHERE local_path = ?`
	err := s.db.QueryRow(query, localPath).Scan(
		&m.LocalPath, &m.RemoteID, &m.ProviderID, storedTime{&m.RemoteUpdatedAt},
	)
	if err != nil {
		return CloudMediaMeta{}, fmt.Errorf("failed to get cloud media meta: %w", err)
	}
	return m, nil
}

// AIScore stores the AI quality analysis result for a single photo.
type AIScore struct {
	PhotoPath         string    `json:"photoPath"`
	OverallScore      float64   `json:"overallScore"`
	FaceCount         int       `json:"faceCount"`
	Provider          string    `json:"provider"`
	ScoredAt          time.Time `json:"scoredAt"`
	AestheticScore    float64   `json:"aestheticScore"`
	SharpnessScore    float64   `json:"sharpnessScore"`
	BestFaceSharpness float64   `json:"bestFaceSharpness"`
	// FileSize and FileModified (Unix nanoseconds) identify the file that was
	// analysed. Both are 0 for scores saved before they were recorded.
	FileSize     int64 `json:"-"`
	FileModified int64 `json:"-"`
	// DescribeFailures is how often the description model failed on this photo
	// since it was analysed.
	DescribeFailures int `json:"-"`
	// AestheticScore and CompositionScore come from the photo description model.
	// They are 0 for photos that it has not described.
	CompositionScore float64 `json:"compositionScore"`
}

// FaceDetection stores a single detected face within a photo.
type FaceDetection struct {
	ID           int64   `json:"id"`
	PhotoPath    string  `json:"photoPath"`
	ClusterID    *int64  `json:"clusterId"`
	BboxX        int     `json:"bboxX"`
	BboxY        int     `json:"bboxY"`
	BboxW        int     `json:"bboxW"`
	BboxH        int     `json:"bboxH"`
	EyeSharpness float64 `json:"eyeSharpness"`
	Expression   float64 `json:"expression"`
	// EyeBlink is 0 (open) to 1 (closed), EyeBlinkNotJudged or EyeBlinkNotChecked.
	EyeBlink   float64 `json:"eyeBlink"`
	Confidence float64 `json:"confidence"`
	Embedding  []byte  `json:"embedding,omitempty"`
}

// What FaceDetection.EyeBlink holds instead of a score.
const (
	EyeBlinkNotJudged  = -1.0 // the eye check could not tell: too small or turned away
	EyeBlinkNotChecked = -2.0 // the face was found without the eye check
)

// FaceCluster represents a group of detected faces identified as the same person.
type FaceCluster struct {
	ID                 int64  `json:"id"`
	FolderPath         string `json:"folderPath"`
	Label              string `json:"label"`
	RepresentativePath string `json:"representativePath"`
	PhotoCount         int    `json:"photoCount"`
	Hidden             bool   `json:"hidden"`
	// PhotoPaths lists the photos of this person. The app fills it in from the
	// detections, it is not stored.
	PhotoPaths []string `json:"photoPaths"`
}

// VLMScoreRow stores a single VLM scoring result.
type VLMScoreRow struct {
	PhotoPath              string  `json:"photoPath"`
	FolderPath             string  `json:"folderPath"`
	Aesthetic              float64 `json:"aesthetic"`
	Composition            float64 `json:"composition"`
	Expression             float64 `json:"expression"`
	TechnicalQual          float64 `json:"technicalQuality"`
	SceneType              string  `json:"sceneType"`
	Issues                 string  `json:"issues"` // JSON array string
	Explanation            string  `json:"explanation"`
	TokensUsed             int     `json:"tokensUsed"`
	ModelName              string  `json:"modelName"`
	ModelVariant           string  `json:"modelVariant"`
	Backend                string  `json:"backend"`
	PromptVersion          int     `json:"promptVersion"`
	CustomInstructionsHash string  `json:"customInstructionsHash"`
	ScoredAt               string  `json:"scoredAt"`
}

// VLMRankingRow stores a single photo's rank within a ranking group.
type VLMRankingRow struct {
	PhotoPath     string  `json:"photoPath"`
	Rank          int     `json:"rank"`
	RelativeScore float64 `json:"relativeScore"`
	Notes         string  `json:"notes"`
	TokensUsed    int     `json:"tokensUsed"`
}

// VLMRankingGroupRow stores a ranking group with its ranked photos.
type VLMRankingGroupRow struct {
	FolderPath             string          `json:"folderPath"`
	GroupLabel             string          `json:"groupLabel"`
	PhotoCount             int             `json:"photoCount"`
	Explanation            string          `json:"explanation"`
	ModelName              string          `json:"modelName"`
	PromptVersion          int             `json:"promptVersion"`
	CustomInstructionsHash string          `json:"customInstructionsHash"`
	Rankings               []VLMRankingRow `json:"rankings"`
}

// TokenUsageRow records token consumption for a batch of VLM calls.
type TokenUsageRow struct {
	Provider     string `json:"provider"`
	FolderPath   string `json:"folderPath"`
	Stage        string `json:"stage"`
	TokensInput  int    `json:"tokensInput"`
	TokensOutput int    `json:"tokensOutput"`
	PhotoCount   int    `json:"photoCount"`
}

// TokenUsageSummary aggregates token usage per provider.
type TokenUsageSummary struct {
	Provider    string `json:"provider"`
	TotalInput  int    `json:"totalInput"`
	TotalOutput int    `json:"totalOutput"`
	TotalPhotos int    `json:"totalPhotos"`
}

// SaveAIScore inserts or replaces an AI quality score for a photo.
func (s *SQLiteStore) SaveAIScore(by trace.By, score *AIScore) error {
	err := s.record(by, func(tx *sql.Tx) error {
		var was struct {
			sharpness, aesthetic float64
			source               int64
		}
		found, err := optionalRow(tx.QueryRow(
			`SELECT sharpness_score, aesthetic_score, source_id FROM ai_scores WHERE photo_path = ?`, score.PhotoPath),
			&was.sharpness, &was.aesthetic, &was.source)
		if err != nil {
			return err
		}
		// A row without a single number only holds a description: nobody measured
		// the photo, so nobody is named for it.
		measured := score.OverallScore != 0 || score.AestheticScore != 0 || score.SharpnessScore != 0 || score.FaceCount != 0
		source := int64(0)
		if measured {
			source = by.Source()
		}
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO ai_scores
			 (photo_path, overall_score, face_count, provider, scored_at,
			  aesthetic_score, sharpness_score, best_face_sharpness, file_size, file_modified, source_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			score.PhotoPath, score.OverallScore, score.FaceCount, score.Provider, time.Now().UTC(),
			score.AestheticScore, score.SharpnessScore, score.BestFaceSharpness,
			score.FileSize, score.FileModified, source,
		); err != nil {
			return err
		}
		if !measured {
			return nil
		}
		entry := trace.Entry{
			Path: score.PhotoPath, Action: trace.ActionScored,
			Value: trace.ScoredValue(score.SharpnessScore, score.AestheticScore),
		}
		if found && was.source != 0 {
			entry.Was, entry.WasSource = trace.ScoredValue(was.sharpness, was.aesthetic), was.source
		}
		_, err = trace.Record(tx, by, entry)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to save AI score: %w", err)
	}
	return nil
}

// AddDescribeFailures counts a failed description for each photo. Saving a new score
// for a photo starts its count over.
func (s *SQLiteStore) AddDescribeFailures(photoPaths []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin describe failure tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after commit
	for _, path := range photoPaths {
		if _, err := tx.Exec(
			`UPDATE ai_scores SET describe_failures = describe_failures + 1 WHERE photo_path = ?`, path,
		); err != nil {
			return fmt.Errorf("failed to count describe failure: %w", err)
		}
	}
	return tx.Commit()
}

// ResetDescribeFailures starts the count of failed descriptions over for all photos.
func (s *SQLiteStore) ResetDescribeFailures() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`UPDATE ai_scores SET describe_failures = 0 WHERE describe_failures > 0`); err != nil {
		return fmt.Errorf("failed to reset describe failures: %w", err)
	}
	return nil
}

// selectAIScore reads AI scores with what the photo description model says about
// the same photo.
const selectAIScore = `SELECT a.photo_path, a.overall_score, a.face_count, a.provider, a.scored_at,
		        COALESCE(v.aesthetic, a.aesthetic_score, 0), COALESCE(a.sharpness_score, 0),
		        COALESCE(a.best_face_sharpness, 0), COALESCE(v.composition, 0),
		        a.file_size, a.file_modified, a.describe_failures
		 FROM ai_scores a LEFT JOIN vlm_scores v ON v.photo_path = a.photo_path`

// GetAIScore retrieves the AI score for a single photo, or nil if not scored.
func (s *SQLiteStore) GetAIScore(photoPath string) (*AIScore, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRow(
		selectAIScore+` WHERE a.photo_path = ?`, photoPath)
	var score AIScore
	err := row.Scan(
		&score.PhotoPath, &score.OverallScore, &score.FaceCount, &score.Provider, storedTime{&score.ScoredAt},
		&score.AestheticScore, &score.SharpnessScore, &score.BestFaceSharpness, &score.CompositionScore,
		&score.FileSize, &score.FileModified, &score.DescribeFailures,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get AI score: %w", err)
	}
	return &score, nil
}

// GetAIScoresForFolder retrieves all AI scores for photos within a folder prefix.
func (s *SQLiteStore) GetAIScoresForFolder(folderPath string) ([]AIScore, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		selectAIScore+` WHERE a.photo_path LIKE ?`,
		dirLikePattern(folderPath),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get AI scores for folder: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var scores []AIScore
	for rows.Next() {
		var score AIScore
		if err := rows.Scan(
			&score.PhotoPath, &score.OverallScore, &score.FaceCount, &score.Provider, storedTime{&score.ScoredAt},
			&score.AestheticScore, &score.SharpnessScore, &score.BestFaceSharpness, &score.CompositionScore,
			&score.FileSize, &score.FileModified, &score.DescribeFailures,
		); err != nil {
			return nil, fmt.Errorf("failed to scan AI score: %w", err)
		}
		scores = append(scores, score)
	}
	return scores, nil
}

// GetFaceClusterPhotos returns the photos in which each person of a folder
// appears, by cluster ID. A photo is listed once per person.
func (s *SQLiteStore) GetFaceClusterPhotos(folderPath string) (map[int64][]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		`SELECT DISTINCT d.cluster_id, d.photo_path FROM face_detections d
		 JOIN face_clusters c ON c.id = d.cluster_id
		 WHERE c.folder_path = ? ORDER BY d.photo_path`, folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get photos of face clusters: %w", err)
	}
	defer func() { _ = rows.Close() }()
	photos := make(map[int64][]string)
	for rows.Next() {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, fmt.Errorf("failed to scan photo of face cluster: %w", err)
		}
		photos[id] = append(photos[id], path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read photos of face clusters: %w", err)
	}
	return photos, nil
}

// SaveFaceCluster adds one person to a folder. The app replaces all of them
// at once with ReplaceFaceClusters; this is how tests set one up.
func (s *SQLiteStore) SaveFaceCluster(by trace.By, cluster *FaceCluster) (id int64, err error) {
	err = s.record(by, func(tx *sql.Tx) error {
		result, err := tx.Exec(
			`INSERT INTO face_clusters (folder_path, label, representative_path, photo_count, hidden, source_id) VALUES (?, ?, ?, ?, 0, ?)`,
			cluster.FolderPath, cluster.Label, cluster.RepresentativePath, cluster.PhotoCount, by.Source(),
		)
		if err != nil {
			return err
		}
		if id, err = result.LastInsertId(); err != nil {
			return err
		}
		return recordPeople(tx, by, cluster.FolderPath, trace.FoundValue(1), "")
	})
	if err != nil {
		return 0, fmt.Errorf("failed to save face cluster: %w", err)
	}
	return id, nil
}

// SaveFaceDetection adds one face to a photo. The app replaces all faces of a
// photo with ReplaceFaceDetections; this is how tests set one up.
func (s *SQLiteStore) SaveFaceDetection(by trace.By, det *FaceDetection) (id int64, err error) {
	err = s.record(by, func(tx *sql.Tx) error {
		if id, err = insertFaceDetection(tx, det); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE face_detections SET source_id = ? WHERE id = ?`, by.Source(), id); err != nil {
			return err
		}
		_, err := trace.Record(tx, by, trace.Entry{Path: det.PhotoPath, Action: trace.ActionFaces, Value: trace.FacesValue(1, 0)})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("failed to save face detection: %w", err)
	}
	return id, nil
}

// insertFaceDetection inserts a face through a database or a transaction.
func insertFaceDetection(db interface {
	Exec(query string, args ...any) (sql.Result, error)
}, det *FaceDetection,
) (int64, error) {
	result, err := db.Exec(
		`INSERT INTO face_detections (photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, expression, confidence, embedding, eye_blink)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		det.PhotoPath, det.ClusterID, det.BboxX, det.BboxY, det.BboxW, det.BboxH,
		det.EyeSharpness, det.Expression, det.Confidence, det.Embedding, det.EyeBlink,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to save face detection: %w", err)
	}
	return result.LastInsertId()
}

// ReplaceFaceDetections stores the faces of one photo in place of the earlier ones.
// It happens in one transaction, because names and merges hang on the earlier faces.
func (s *SQLiteStore) ReplaceFaceDetections(by trace.By, photoPath string, faces []FaceDetection, eyesClosed int) error {
	err := s.record(by, func(tx *sql.Tx) error {
		var earlier, wasSource int64
		if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(source_id), 0) FROM face_detections WHERE photo_path = ?`,
			photoPath).Scan(&earlier, &wasSource); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM face_detections WHERE photo_path = ?`, photoPath); err != nil {
			return fmt.Errorf("failed to delete face detections: %w", err)
		}
		for i := range faces {
			id, err := insertFaceDetection(tx, &faces[i])
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE face_detections SET source_id = ? WHERE id = ?`, by.Source(), id); err != nil {
				return err
			}
		}
		entry := trace.Entry{Path: photoPath, Action: trace.ActionFaces, Value: trace.FacesValue(len(faces), eyesClosed), WasSource: wasSource}
		if earlier > 0 {
			entry.Was = fmt.Sprintf("faces=%d", earlier)
		}
		_, err := trace.Record(tx, by, entry)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to replace the faces of %s: %w", photoPath, err)
	}
	return nil
}

// GetFaceDetections retrieves all face detections for a photo.
func (s *SQLiteStore) GetFaceDetections(photoPath string) ([]FaceDetection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		`SELECT id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, expression, confidence, embedding, eye_blink
		 FROM face_detections WHERE photo_path = ?`, photoPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get face detections: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var dets []FaceDetection
	for rows.Next() {
		var det FaceDetection
		if err := rows.Scan(&det.ID, &det.PhotoPath, &det.ClusterID, &det.BboxX, &det.BboxY, &det.BboxW, &det.BboxH,
			&det.EyeSharpness, &det.Expression, &det.Confidence, &det.Embedding, &det.EyeBlink); err != nil {
			return nil, fmt.Errorf("failed to scan face detection: %w", err)
		}
		dets = append(dets, det)
	}
	return dets, nil
}

// GetFaceDetectionsForCluster retrieves all face detections assigned to a cluster.
func (s *SQLiteStore) GetFaceDetectionsForCluster(clusterID int64) ([]FaceDetection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		`SELECT id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, expression, confidence, embedding, eye_blink
		 FROM face_detections WHERE cluster_id = ?`, clusterID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get face detections for cluster: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var dets []FaceDetection
	for rows.Next() {
		var det FaceDetection
		if err := rows.Scan(&det.ID, &det.PhotoPath, &det.ClusterID, &det.BboxX, &det.BboxY, &det.BboxW, &det.BboxH,
			&det.EyeSharpness, &det.Expression, &det.Confidence, &det.Embedding, &det.EyeBlink); err != nil {
			return nil, fmt.Errorf("failed to scan face detection: %w", err)
		}
		dets = append(dets, det)
	}
	return dets, nil
}

// GetFaceClusters retrieves visible (non-hidden) face clusters for a folder.
func (s *SQLiteStore) GetFaceClusters(folderPath string) ([]FaceCluster, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		`SELECT id, folder_path, label, representative_path, photo_count, hidden FROM face_clusters WHERE folder_path = ? AND hidden = 0`,
		folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get face clusters: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanFaceClusters(rows)
}

// GetAllFaceClusters retrieves all face clusters for a folder (including hidden).
func (s *SQLiteStore) GetAllFaceClusters(folderPath string) ([]FaceCluster, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(
		`SELECT id, folder_path, label, representative_path, photo_count, hidden FROM face_clusters WHERE folder_path = ?`,
		folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get all face clusters: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanFaceClusters(rows)
}

func scanFaceClusters(rows *sql.Rows) ([]FaceCluster, error) {
	var clusters []FaceCluster
	for rows.Next() {
		var c FaceCluster
		var hiddenInt int
		if err := rows.Scan(&c.ID, &c.FolderPath, &c.Label, &c.RepresentativePath, &c.PhotoCount, &hiddenInt); err != nil {
			return nil, fmt.Errorf("failed to scan face cluster: %w", err)
		}
		c.Hidden = hiddenInt != 0
		clusters = append(clusters, c)
	}
	return clusters, nil
}

// RenameFaceCluster updates the label for a face cluster.
//
// The ranking of the person's photos follows, because rankings are stored by label.
func (s *SQLiteStore) RenameFaceCluster(by trace.By, clusterID int64, label string) error {
	return s.record(by, func(tx *sql.Tx) error {
		var folderPath, oldLabel string
		err := tx.QueryRow(`SELECT folder_path, label FROM face_clusters WHERE id = ?`, clusterID).Scan(&folderPath, &oldLabel)
		if err != nil {
			return fmt.Errorf("failed to look up face cluster %d: %w", clusterID, err)
		}
		if label == oldLabel {
			return nil
		}
		if _, err := tx.Exec(`UPDATE face_clusters SET label = ? WHERE id = ?`, label, clusterID); err != nil {
			return fmt.Errorf("failed to rename face cluster: %w", err)
		}
		if err := recordPeople(tx, by, folderPath, trace.PeopleValue("renamed", label), oldLabel); err != nil {
			return err
		}

		// Labels need not be unique. A ranking that may be about another person with
		// either label stays where it is, and the next analysis sorts it out.
		var shared int
		err = tx.QueryRow(
			`SELECT COUNT(*) FROM face_clusters WHERE folder_path = ? AND id <> ? AND label IN (?, ?)`,
			folderPath, clusterID, oldLabel, label,
		).Scan(&shared)
		if err != nil {
			return fmt.Errorf("failed to look up people with the same name: %w", err)
		}
		if shared != 0 {
			return nil
		}
		// A ranking left behind under the new label is about nobody any more.
		if err := recordCleared(tx, by, trace.WhatRanking, trace.WhyOutdated,
			clearedRankings+`WHERE folder_path = ? AND group_label = ?`, folderPath, label); err != nil {
			return err
		}
		if err := deleteVLMRankingTx(tx, folderPath, label); err != nil {
			return err
		}
		for _, table := range []string{"vlm_ranking_groups", "vlm_rankings"} {
			//nolint:gosec // the table names are the constants above
			query := `UPDATE ` + table + ` SET group_label = ? WHERE folder_path = ? AND group_label = ?`
			if _, err := tx.Exec(query, label, folderPath, oldLabel); err != nil {
				return fmt.Errorf("failed to rename ranking in %s: %w", table, err)
			}
		}
		return nil
	})
}

// MergeFaceClusters merges sourceID into targetID: reassigns detections, sums counts, deletes source.
// All three mutations are wrapped in a single transaction for atomicity.
func (s *SQLiteStore) MergeFaceClusters(by trace.By, sourceID, targetID int64) error {
	if err := by.Check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after commit

	// Both must exist: moving faces to a person who was deleted in the meantime,
	// for example by a new analysis, would leave them in no group at all.
	var found int
	err = tx.QueryRow(
		`SELECT COUNT(*) FROM face_clusters t JOIN face_clusters s ON s.folder_path = t.folder_path
		 WHERE t.id = ? AND s.id = ? AND t.id <> s.id`, targetID, sourceID,
	).Scan(&found)
	if err != nil {
		return fmt.Errorf("failed to look up face clusters: %w", err)
	}
	if found == 0 {
		return fmt.Errorf("cannot merge person %d into %d: they are the same or no longer exist in one folder", sourceID, targetID)
	}

	var folderPath, from, into string
	if err := tx.QueryRow(`SELECT t.folder_path, s.label, t.label FROM face_clusters t, face_clusters s WHERE t.id = ? AND s.id = ?`,
		targetID, sourceID).Scan(&folderPath, &from, &into); err != nil {
		return fmt.Errorf("failed to look up the people to merge: %w", err)
	}
	if err := recordPeople(tx, by, folderPath, trace.PeopleValue("merged", into), from); err != nil {
		return err
	}

	if err := rememberMerge(tx, folderPath, sourceID, targetID); err != nil {
		return err
	}

	// Reassign all detections from source to target.
	_, err = tx.Exec(`UPDATE face_detections SET cluster_id = ? WHERE cluster_id = ?`, targetID, sourceID)
	if err != nil {
		return fmt.Errorf("failed to reassign detections: %w", err)
	}

	// Update target photo count.
	_, err = tx.Exec(`UPDATE face_clusters SET photo_count = photo_count + (SELECT photo_count FROM face_clusters WHERE id = ?) WHERE id = ?`, sourceID, targetID)
	if err != nil {
		return fmt.Errorf("failed to update photo count: %w", err)
	}

	// Delete source cluster.
	_, err = tx.Exec(`DELETE FROM face_clusters WHERE id = ?`, sourceID)
	if err != nil {
		return fmt.Errorf("failed to delete source cluster: %w", err)
	}

	return tx.Commit()
}

// HideFaceCluster sets the hidden flag on a cluster.
func (s *SQLiteStore) HideFaceCluster(by trace.By, clusterID int64, hidden bool) error {
	err := s.record(by, func(tx *sql.Tx) error {
		var folderPath, label string
		var was bool
		found, err := optionalRow(tx.QueryRow(`SELECT folder_path, label, hidden FROM face_clusters WHERE id = ?`, clusterID),
			&folderPath, &label, &was)
		if err != nil || !found || was == hidden {
			return err
		}
		if _, err := tx.Exec(`UPDATE face_clusters SET hidden = ? WHERE id = ?`, hidden, clusterID); err != nil {
			return err
		}
		change := "shown"
		if hidden {
			change = "hidden"
		}
		return recordPeople(tx, by, folderPath, trace.PeopleValue(change, label), "")
	})
	if err != nil {
		return fmt.Errorf("failed to hide face cluster: %w", err)
	}
	return nil
}

// recordPeople writes the line of a folder about the people in it.
func recordPeople(tx *sql.Tx, by trace.By, folderPath, value, was string) error {
	run, err := trace.Within(tx, by, trace.RunPeople, folderPath)
	if err != nil {
		return err
	}
	_, err = trace.Record(tx, run, trace.Entry{Action: trace.ActionPeople, Value: value, Was: was})
	return err
}

// markScoresOutdatedQuery empties the provider of the scores under a folder, so
// that the photos are scored again.
const markScoresOutdatedQuery = `UPDATE ai_scores SET describe_failures = 0,
	provider = CASE WHEN provider LIKE '%+upright' THEN 'outdated:+upright' ELSE '' END
	WHERE photo_path LIKE ?`

// MarkAIScoresOutdated makes the next analysis score every photo of a folder
// again, but keeps the descriptions and rankings: a paid
// description is only replaced once the new one has arrived. A score made from a
// turned RAW photo that was read upright stays marked as such, or the next
// analysis would take it for a sideways one and drop the description.
func (s *SQLiteStore) MarkAIScoresOutdated(folderPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.db.Exec(markScoresOutdatedQuery, dirLikePattern(folderPath)); err != nil {
		return fmt.Errorf("failed to mark AI scores as outdated: %w", err)
	}
	return nil
}

// DeleteFacesForFolder forgets the faces and people of a folder, and nothing else.
func (s *SQLiteStore) DeleteFacesForFolder(by trace.By, folderPath string) error {
	return s.record(by, func(tx *sql.Tx) error {
		under := dirLikePattern(folderPath)
		if err := recordCleared(tx, by, trace.WhatFaces, trace.WhyAsked,
			clearedFaces+`WHERE photo_path LIKE ?`+byPhoto, under); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM face_detections WHERE photo_path LIKE ?`, under); err != nil {
			return fmt.Errorf("failed to delete face detections: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM face_merges WHERE folder_path = ? OR folder_path LIKE ?`, folderPath, under); err != nil {
			return fmt.Errorf("failed to delete merges: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM face_clusters WHERE folder_path = ?`, folderPath); err != nil {
			return fmt.Errorf("failed to delete face clusters: %w", err)
		}
		return nil
	})
}

// LocalDescriptions names what the engines on this computer make. Anything else
// came from an AI provider and was paid for.
type LocalDescriptions struct {
	Backends []string // of descriptions
	Models   []string // of rankings, which don't record their backend
}

// OutdateAIData makes the next analysis process every photo of a folder again.
// Descriptions and rankings of the local engine are removed. Those of a provider
// cost money to make, so they stay, marked as made with an earlier prompt: the
// local engine replaces each one only once its own is ready, and they all remain
// on a computer that has no engine. Scores stay until they are replaced, and so
// do people, unless forgetPeople is set.
//
// One transaction, so that a failure partway cannot leave cleared people beside
// descriptions that still look current.
func (s *SQLiteStore) OutdateAIData(by trace.By, folderPath string, forgetPeople bool, local LocalDescriptions) error {
	if err := by.Check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin AI data outdate tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after Commit

	type statement struct {
		query string
		args  []any
	}
	under := dirLikePattern(folderPath)
	statements := []statement{{query: markScoresOutdatedQuery, args: []any{under}}}
	if forgetPeople {
		statements = append(statements,
			statement{query: `DELETE FROM face_detections WHERE photo_path LIKE ?`, args: []any{under}},
			statement{query: `DELETE FROM face_merges WHERE folder_path = ?`, args: []any{folderPath}},
			statement{query: `DELETE FROM face_clusters WHERE folder_path = ?`, args: []any{folderPath}})
	}
	for _, backend := range local.Backends {
		statements = append(statements,
			statement{query: `DELETE FROM vlm_scores WHERE folder_path = ? AND backend = ?`, args: []any{folderPath, backend}})
	}
	for _, model := range local.Models {
		statements = append(statements,
			statement{query: `DELETE FROM vlm_rankings WHERE folder_path = ? AND model_name = ?`, args: []any{folderPath, model}},
			statement{query: `DELETE FROM vlm_ranking_groups WHERE folder_path = ? AND model_name = ?`, args: []any{folderPath, model}})
	}
	for _, query := range []string{
		`UPDATE vlm_scores SET prompt_version = 0 WHERE folder_path = ?`,
		`UPDATE vlm_rankings SET prompt_version = 0 WHERE folder_path = ?`,
		`UPDATE vlm_ranking_groups SET prompt_version = 0 WHERE folder_path = ?`,
	} {
		statements = append(statements, statement{query: query, args: []any{folderPath}})
	}
	if forgetPeople {
		if err := recordCleared(tx, by, trace.WhatFaces, trace.WhyAsked,
			clearedFaces+`WHERE photo_path LIKE ?`+byPhoto, under); err != nil {
			return err
		}
	}
	for _, backend := range local.Backends {
		if err := recordCleared(tx, by, trace.WhatDescription, trace.WhyAsked,
			clearedDescriptions+`WHERE folder_path = ? AND backend = ?`, folderPath, backend); err != nil {
			return err
		}
	}
	for _, model := range local.Models {
		if err := recordCleared(tx, by, trace.WhatRanking, trace.WhyAsked,
			clearedRankings+`WHERE folder_path = ? AND model_name = ?`, folderPath, model); err != nil {
			return err
		}
	}
	for _, st := range statements {
		if _, err := tx.Exec(st.query, st.args...); err != nil {
			return fmt.Errorf("failed to mark AI data as outdated: %w", err)
		}
	}
	return tx.Commit()
}

// CountPaidDescriptions returns how many descriptions came from a provider.
func (s *SQLiteStore) CountPaidDescriptions(local LocalDescriptions) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT backend, COUNT(*) FROM vlm_scores WHERE backend != '' GROUP BY backend`)
	if err != nil {
		return 0, fmt.Errorf("failed to count paid descriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	paid := 0
	for rows.Next() {
		var backend string
		var count int
		if err := rows.Scan(&backend, &count); err != nil {
			return 0, fmt.Errorf("failed to count paid descriptions: %w", err)
		}
		if !slices.Contains(local.Backends, backend) {
			paid += count
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("failed to count paid descriptions: %w", err)
	}
	return paid, nil
}

// PersonFaces is a person along with the faces that belong to them.
type PersonFaces struct {
	FaceCluster
	DetectionIDs []int64
}

// ReplaceFaceClusters stores the people of a folder in place of the earlier ones. It
// happens in one transaction, because names, merges and hidden people exist only in
// the earlier ones until the new ones are saved. Scores and faces stay.
func (s *SQLiteStore) ReplaceFaceClusters(by trace.By, folderPath string, people []PersonFaces) error {
	if err := by.Check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin people replace tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after commit

	if _, err := tx.Exec(
		`UPDATE face_detections SET cluster_id = NULL
		 WHERE cluster_id IN (SELECT id FROM face_clusters WHERE folder_path = ?)`, folderPath,
	); err != nil {
		return fmt.Errorf("failed to detach faces: %w", err)
	}
	// The groups are made anew, so an earlier merge can't be taken back.
	if _, err := tx.Exec(`DELETE FROM face_merges WHERE folder_path = ?`, folderPath); err != nil {
		return fmt.Errorf("failed to delete merges: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM face_clusters WHERE folder_path = ?`, folderPath); err != nil {
		return fmt.Errorf("failed to delete face clusters: %w", err)
	}
	for i := range people {
		person := &people[i]
		result, err := tx.Exec(
			`INSERT INTO face_clusters (folder_path, label, representative_path, photo_count, hidden, source_id) VALUES (?, ?, ?, ?, ?, ?)`,
			folderPath, person.Label, person.RepresentativePath, person.PhotoCount, person.Hidden, by.Source(),
		)
		if err != nil {
			return fmt.Errorf("failed to save face cluster: %w", err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return fmt.Errorf("failed to get face cluster ID: %w", err)
		}
		for _, detectionID := range person.DetectionIDs {
			if _, err := tx.Exec(`UPDATE face_detections SET cluster_id = ? WHERE id = ?`, id, detectionID); err != nil {
				return fmt.Errorf("failed to assign face: %w", err)
			}
		}
	}
	if err := recordPeople(tx, by, folderPath, trace.FoundValue(len(people)), ""); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveVLMScore inserts or replaces a VLM score for a photo.
func (s *SQLiteStore) SaveVLMScore(by trace.By, score VLMScoreRow) error {
	return s.saveVLMScore(by, &score, trace.DescribedValue(score.Aesthetic, score.Composition), "")
}

// CopyVLMScore gives the other file of a shot the description of the file at
// from. The result stays by whoever made that one, and the record says that it
// was copied, not that a model looked twice.
func (s *SQLiteStore) CopyVLMScore(by trace.By, from string, score VLMScoreRow) error {
	return s.saveVLMScore(by, &score, trace.CopiedValue, from)
}

func (s *SQLiteStore) saveVLMScore(by trace.By, score *VLMScoreRow, value, from string) error {
	err := s.record(by, func(tx *sql.Tx) error {
		entry := trace.Entry{Path: score.PhotoPath, Action: trace.ActionDescribed, Value: value}
		var aesthetic, composition float64
		found, err := optionalRow(tx.QueryRow(
			`SELECT aesthetic, composition, source_id FROM vlm_scores WHERE photo_path = ?`, score.PhotoPath),
			&aesthetic, &composition, &entry.WasSource)
		if err != nil {
			return err
		}
		if found {
			entry.Was = trace.DescribedValue(aesthetic, composition)
		}
		// at is when the description was made, which the window says.
		maker, at := by.Source(), score.ScoredAt
		if from != "" {
			// A copy was made when and by whom its original was: 0 and "" for one
			// from before the record, which stays that.
			if _, err := optionalRow(tx.QueryRow(`SELECT source_id, scored_at FROM vlm_scores WHERE photo_path = ?`, from), &maker, &at); err != nil {
				return err
			}
		} else if at == "" {
			at = time.Now().UTC().Format(time.RFC3339)
		}
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO vlm_scores
			 (photo_path, folder_path, aesthetic, composition, expression, technical_quality,
			  scene_type, issues, explanation, tokens_used, model_name, model_variant,
			  backend, prompt_version, custom_instructions_hash, scored_at, source_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			score.PhotoPath, score.FolderPath, score.Aesthetic, score.Composition, score.Expression,
			score.TechnicalQual, score.SceneType, score.Issues, score.Explanation, score.TokensUsed,
			score.ModelName, score.ModelVariant, score.Backend, score.PromptVersion,
			score.CustomInstructionsHash, at, maker,
		); err != nil {
			return err
		}
		_, err = trace.Record(tx, by, entry)
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to save VLM score: %w", err)
	}
	return nil
}

// GetVLMScore retrieves the VLM score for a single photo, or nil if not scored.
// Callers that need cache-hit semantics must compare the returned row's
// PromptVersion and CustomInstructionsHash against the current values — stale
// rows are returned unchanged so the UI can still display historic scores.
func (s *SQLiteStore) GetVLMScore(photoPath string) (*VLMScoreRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var row VLMScoreRow
	err := s.db.QueryRow(
		`SELECT photo_path, folder_path, aesthetic, composition, expression, technical_quality,
		        scene_type, issues, explanation, tokens_used, model_name, model_variant,
		        backend, prompt_version, custom_instructions_hash, scored_at
		 FROM vlm_scores WHERE photo_path = ?`, photoPath,
	).Scan(
		&row.PhotoPath, &row.FolderPath, &row.Aesthetic, &row.Composition, &row.Expression,
		&row.TechnicalQual, &row.SceneType, &row.Issues, &row.Explanation, &row.TokensUsed,
		&row.ModelName, &row.ModelVariant, &row.Backend, &row.PromptVersion,
		&row.CustomInstructionsHash, &row.ScoredAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get VLM score: %w", err)
	}
	return &row, nil
}

// CountVLMModels returns how many models the descriptions of a folder come from,
// so that the window names the model only where it says something.
func (s *SQLiteStore) CountVLMModels(folderPath string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var n int
	err := s.db.QueryRow(`SELECT COUNT(DISTINCT model_name) FROM vlm_scores WHERE folder_path = ?`, folderPath).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("failed to count the description models: %w", err)
	}
	return n, nil
}

// GetVLMScoresForFolder retrieves all VLM scores for photos within a folder.
func (s *SQLiteStore) GetVLMScoresForFolder(folderPath string) ([]VLMScoreRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(
		`SELECT photo_path, folder_path, aesthetic, composition, expression, technical_quality,
		        scene_type, issues, explanation, tokens_used, model_name, model_variant,
		        backend, prompt_version, custom_instructions_hash, scored_at
		 FROM vlm_scores WHERE folder_path = ?`, folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get VLM scores for folder: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var scores []VLMScoreRow
	for rows.Next() {
		var row VLMScoreRow
		if err := rows.Scan(
			&row.PhotoPath, &row.FolderPath, &row.Aesthetic, &row.Composition, &row.Expression,
			&row.TechnicalQual, &row.SceneType, &row.Issues, &row.Explanation, &row.TokensUsed,
			&row.ModelName, &row.ModelVariant, &row.Backend, &row.PromptVersion,
			&row.CustomInstructionsHash, &row.ScoredAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan VLM score: %w", err)
		}
		scores = append(scores, row)
	}
	return scores, nil
}

// DeleteVLMDataForFolder removes all VLM scores, rankings, and ranking groups for a folder.
//
// The three DELETEs share a transaction so a partial failure cannot leave
// the folder with ranking rows whose parent scores were already removed.
func (s *SQLiteStore) DeleteVLMDataForFolder(by trace.By, folderPath string) error {
	return s.record(by, func(tx *sql.Tx) error {
		return deleteVLMDataForFolderTx(tx, by, folderPath)
	})
}

// deleteVLMDataForFolderTx issues the three VLM DELETEs on an existing
// transaction. Callers are responsible for holding s.mu and for Commit/Rollback.
func deleteVLMDataForFolderTx(tx *sql.Tx, by trace.By, folderPath string) error {
	if err := recordCleared(tx, by, trace.WhatDescription, trace.WhyAsked,
		clearedDescriptions+`WHERE folder_path = ?`, folderPath); err != nil {
		return err
	}
	if err := recordCleared(tx, by, trace.WhatRanking, trace.WhyAsked,
		clearedRankings+`WHERE folder_path = ?`, folderPath); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM vlm_scores WHERE folder_path = ?`, folderPath); err != nil {
		return fmt.Errorf("failed to delete VLM scores: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM vlm_rankings WHERE folder_path = ?`, folderPath); err != nil {
		return fmt.Errorf("failed to delete VLM rankings: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM vlm_ranking_groups WHERE folder_path = ?`, folderPath); err != nil {
		return fmt.Errorf("failed to delete VLM ranking groups: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE ai_scores SET describe_failures = 0 WHERE photo_path LIKE ?`, dirLikePattern(folderPath),
	); err != nil {
		return fmt.Errorf("failed to reset describe failures: %w", err)
	}
	return nil
}

// ClearAllVLMData deletes all VLM scores, rankings, and token usage across all folders.
func (s *SQLiteStore) ClearAllVLMData(by trace.By) error {
	return s.record(by, func(tx *sql.Tx) error {
		if err := recordCleared(tx, by, trace.WhatDescription, trace.WhyAsked, clearedDescriptions); err != nil {
			return err
		}
		if err := recordCleared(tx, by, trace.WhatRanking, trace.WhyAsked, clearedRankings); err != nil {
			return err
		}
		for _, statement := range []string{
			`DELETE FROM vlm_scores`,
			`DELETE FROM vlm_rankings`,
			`DELETE FROM vlm_ranking_groups`,
			`DELETE FROM vlm_token_usage`,
			`UPDATE ai_scores SET describe_failures = 0`,
		} {
			if _, err := tx.Exec(statement); err != nil {
				return fmt.Errorf("failed to clear the VLM data: %w", err)
			}
		}
		return nil
	})
}

// GetStaleVLMFolders returns distinct folder paths that hold VLM scores which
// are stale against the current prompt version or the current custom-instructions
// hash. A folder is stale when ANY of its cached scores used an older
// prompt_version OR a different custom_instructions_hash. Callers display this
// to prompt a re-run.
func (s *SQLiteStore) GetStaleVLMFolders(currentPromptVersion int, currentHash string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(
		`SELECT DISTINCT folder_path FROM vlm_scores
		  WHERE prompt_version < ? OR custom_instructions_hash != ?`,
		currentPromptVersion, currentHash,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get stale VLM folders: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var folders []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, fmt.Errorf("failed to scan stale VLM folder: %w", err)
		}
		folders = append(folders, folder)
	}
	return folders, nil
}

// SaveVLMRanking saves a ranking group and its individual photo rankings in a transaction.
func (s *SQLiteStore) SaveVLMRanking(by trace.By, group VLMRankingGroupRow) error {
	if err := by.Check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // no-op after commit

	was, err := earlierRanks(tx, group.FolderPath, group.GroupLabel)
	if err != nil {
		return err
	}
	// Otherwise photos that are no longer in the group would stay in its ranking.
	if err := deleteVLMRankingTx(tx, group.FolderPath, group.GroupLabel); err != nil {
		return err
	}

	_, err = tx.Exec(
		`INSERT OR REPLACE INTO vlm_ranking_groups
		 (folder_path, group_label, photo_count, explanation, model_name, prompt_version, custom_instructions_hash, source_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		group.FolderPath, group.GroupLabel, group.PhotoCount,
		group.Explanation, group.ModelName, group.PromptVersion, group.CustomInstructionsHash, by.Source(),
	)
	if err != nil {
		return fmt.Errorf("failed to save VLM ranking group: %w", err)
	}

	for _, r := range group.Rankings {
		_, err = tx.Exec(
			`INSERT OR REPLACE INTO vlm_rankings
			 (folder_path, group_label, photo_path, rank, relative_score, notes, tokens_used, model_name, prompt_version, custom_instructions_hash, source_id)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			group.FolderPath, group.GroupLabel, r.PhotoPath, r.Rank,
			r.RelativeScore, r.Notes, r.TokensUsed, group.ModelName, group.PromptVersion,
			group.CustomInstructionsHash, by.Source(),
		)
		if err != nil {
			return fmt.Errorf("failed to save VLM ranking row: %w", err)
		}
	}

	entries := make([]trace.Entry, len(group.Rankings))
	for i, r := range group.Rankings {
		entry := was[r.PhotoPath]
		entry.Path, entry.Action = r.PhotoPath, trace.ActionRanked
		entry.Value = trace.RankedValue(r.Rank, len(group.Rankings))
		entries[i] = entry
	}
	if _, err := trace.Record(tx, by, entries...); err != nil {
		return err
	}
	return tx.Commit()
}

// earlierRanks returns what the ranking of a group said about each photo, as the
// replaced part of a line of history.
func earlierRanks(tx *sql.Tx, folderPath, groupLabel string) (was map[string]trace.Entry, err error) {
	rows, err := tx.Query(`SELECT photo_path, rank, source_id, COUNT(*) OVER () FROM vlm_rankings
		WHERE folder_path = ? AND group_label = ?`, folderPath, groupLabel)
	if err != nil {
		return nil, fmt.Errorf("failed to read the earlier ranking: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close the query of the earlier ranking: %w", closeErr)
		}
	}()
	was = map[string]trace.Entry{}
	for rows.Next() {
		var path string
		var rank, of int
		var entry trace.Entry
		if err := rows.Scan(&path, &rank, &entry.WasSource, &of); err != nil {
			return nil, fmt.Errorf("failed to read the earlier ranking: %w", err)
		}
		entry.Was = trace.RankedValue(rank, of)
		was[path] = entry
	}
	return was, rows.Err()
}

// DeleteVLMRanking removes the ranking of one group of photos.
func (s *SQLiteStore) DeleteVLMRanking(by trace.By, folderPath, groupLabel string) error {
	return s.record(by, func(tx *sql.Tx) error {
		if err := recordCleared(tx, by, trace.WhatRanking, trace.WhyOutdated,
			clearedRankings+`WHERE folder_path = ? AND group_label = ?`, folderPath, groupLabel); err != nil {
			return err
		}
		return deleteVLMRankingTx(tx, folderPath, groupLabel)
	})
}

// deleteVLMRankingTx removes one ranking on an existing transaction.
func deleteVLMRankingTx(tx *sql.Tx, folderPath, groupLabel string) error {
	if _, err := tx.Exec(
		`DELETE FROM vlm_rankings WHERE folder_path = ? AND group_label = ?`, folderPath, groupLabel,
	); err != nil {
		return fmt.Errorf("failed to delete ranking: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM vlm_ranking_groups WHERE folder_path = ? AND group_label = ?`, folderPath, groupLabel,
	); err != nil {
		return fmt.Errorf("failed to delete ranking group: %w", err)
	}
	return nil
}

// DeleteVLMDataForPhoto removes the description of a photo and every ranking that
// includes it. It is for a photo whose file was replaced or edited.
func (s *SQLiteStore) DeleteVLMDataForPhoto(by trace.By, photoPath string, why trace.Why) error {
	return s.record(by, func(tx *sql.Tx) error {
		return deleteVLMDataForPhotoTx(tx, by, photoPath, why)
	})
}

func deleteVLMDataForPhotoTx(tx *sql.Tx, by trace.By, photoPath string, why trace.Why) error {
	if err := recordCleared(tx, by, trace.WhatDescription, why, clearedDescriptions+`WHERE photo_path = ?`, photoPath); err != nil {
		return err
	}
	if err := recordCleared(tx, by, trace.WhatRanking, why, clearedRankings+inGroupOfPhoto, photoPath); err != nil {
		return err
	}
	for _, statement := range photoVLMDeletes {
		if _, err := tx.Exec(statement, photoPath); err != nil {
			return fmt.Errorf("failed to delete AI data of photo: %w", err)
		}
	}
	return nil
}

// DeleteAIDataForPhoto removes everything that the AI found out about one photo.
func (s *SQLiteStore) DeleteAIDataForPhoto(by trace.By, photoPath string, why trace.Why) error {
	return s.record(by, func(tx *sql.Tx) error {
		if err := recordCleared(tx, by, trace.WhatScores, why, clearedScores+`WHERE photo_path = ?`, photoPath); err != nil {
			return err
		}
		if err := recordCleared(tx, by, trace.WhatFaces, why, clearedFaces+`WHERE photo_path = ?`+byPhoto, photoPath); err != nil {
			return err
		}
		for _, statement := range []string{
			`DELETE FROM face_detections WHERE photo_path = ?`,
			`DELETE FROM ai_scores WHERE photo_path = ?`,
		} {
			if _, err := tx.Exec(statement, photoPath); err != nil {
				return fmt.Errorf("failed to delete AI data of photo: %w", err)
			}
		}
		return deleteVLMDataForPhotoTx(tx, by, photoPath, why)
	})
}

// photoVLMDeletes remove a photo's description and rankings. The rankings come last,
// because their groups are found through them.
var photoVLMDeletes = []string{
	`DELETE FROM vlm_scores WHERE photo_path = ?`,
	`DELETE FROM vlm_ranking_groups WHERE (folder_path, group_label) IN
	 (SELECT folder_path, group_label FROM vlm_rankings WHERE photo_path = ?)`,
	`DELETE FROM vlm_rankings WHERE (folder_path, group_label) IN
	 (SELECT folder_path, group_label FROM vlm_rankings WHERE photo_path = ?)`,
}

// GetVLMRankingsForFolder loads all ranking groups for a folder including their individual rankings.
func (s *SQLiteStore) GetVLMRankingsForFolder(folderPath string) ([]VLMRankingGroupRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Single LEFT JOIN instead of the previous 1+N query pattern. The old
	// shape issued one "list groups" query followed by a "list rankings"
	// query per group, all while holding s.mu.RLock — with one write
	// transaction blocked for the whole fan-out. This version fetches the
	// flattened group×ranking tuple set once and aggregates in-memory.
	//
	// ORDER BY group_label keeps rows for a given group contiguous so the
	// map-less aggregator below can preserve insertion order without a
	// second pass. Within a group, ORDER BY rank ASC matches the previous
	// per-group sort. SQLite orders NULLs first by default, which places
	// the synthetic NULL row for an empty group (zero rankings) at the
	// top of its group block — we skip it via photoPath.Valid.
	rows, err := s.db.Query(
		`SELECT g.folder_path, g.group_label, g.photo_count, g.explanation, g.model_name, g.prompt_version,
		        g.custom_instructions_hash,
		        r.photo_path, r.rank, r.relative_score, r.notes, r.tokens_used
		   FROM vlm_ranking_groups g
		   LEFT JOIN vlm_rankings r
		     ON g.folder_path = r.folder_path AND g.group_label = r.group_label
		  WHERE g.folder_path = ?
		  ORDER BY g.group_label, r.rank ASC`,
		folderPath,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query VLM rankings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	// groupIndex maps group_label -> index in groups so we can append new
	// ranking rows without a second lookup pass. Contiguous-by-group
	// ordering means the map never grows beyond the distinct group count.
	groupIndex := make(map[string]int)
	var groups []VLMRankingGroupRow

	for rows.Next() {
		var g VLMRankingGroupRow
		var (
			photoPath  sql.NullString
			rank       sql.NullInt64
			relScore   sql.NullFloat64
			notes      sql.NullString
			tokensUsed sql.NullInt64
		)
		if err := rows.Scan(
			&g.FolderPath, &g.GroupLabel, &g.PhotoCount, &g.Explanation, &g.ModelName, &g.PromptVersion,
			&g.CustomInstructionsHash,
			&photoPath, &rank, &relScore, &notes, &tokensUsed,
		); err != nil {
			return nil, fmt.Errorf("failed to scan VLM ranking row: %w", err)
		}

		idx, ok := groupIndex[g.GroupLabel]
		if !ok {
			idx = len(groups)
			groupIndex[g.GroupLabel] = idx
			groups = append(groups, g)
		}
		// A group with zero rankings still produces one row (NULL ranking
		// columns) from the LEFT JOIN. Skip those so empty groups end up
		// with a nil Rankings slice instead of a phantom zero-value row.
		if photoPath.Valid {
			groups[idx].Rankings = append(groups[idx].Rankings, VLMRankingRow{
				PhotoPath:     photoPath.String,
				Rank:          int(rank.Int64),
				RelativeScore: relScore.Float64,
				Notes:         notes.String,
				TokensUsed:    int(tokensUsed.Int64),
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("VLM rankings iteration error: %w", err)
	}

	return groups, nil
}

// RecordTokenUsage inserts a token usage record.
func (s *SQLiteStore) RecordTokenUsage(usage TokenUsageRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(
		`INSERT INTO vlm_token_usage (provider, folder_path, stage, tokens_input, tokens_output, photo_count)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		usage.Provider, usage.FolderPath, usage.Stage,
		usage.TokensInput, usage.TokensOutput, usage.PhotoCount,
	)
	if err != nil {
		return fmt.Errorf("failed to record token usage: %w", err)
	}
	return nil
}

// localMonth is the month of a recorded_at in local time, as the ledger of the
// providers counts it.
const localMonth = `strftime('%Y-%m', recorded_at, 'localtime')`

// TokenUsageOfMonth returns what the local engine used in a month written as
// "2026-12", by provider. TotalPhotos is the photos
// described: the count of a ranking record is of people, not photos.
func (s *SQLiteStore) TokenUsageOfMonth(month string) (summaries []TokenUsageSummary, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(
		`SELECT provider, SUM(tokens_input), SUM(tokens_output),
		 SUM(CASE WHEN stage = 'stage4' THEN photo_count ELSE 0 END)
		 FROM vlm_token_usage WHERE `+localMonth+` = ? GROUP BY provider ORDER BY provider`, month)
	if err != nil {
		return nil, fmt.Errorf("failed to get the token usage of a month: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var s TokenUsageSummary
		if err := rows.Scan(&s.Provider, &s.TotalInput, &s.TotalOutput, &s.TotalPhotos); err != nil {
			return nil, fmt.Errorf("failed to scan token usage summary: %w", err)
		}
		summaries = append(summaries, s)
	}
	return summaries, rows.Err()
}

// TokenUsageMonths returns the months in which the local engine was used.
func (s *SQLiteStore) TokenUsageMonths() (months []string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT DISTINCT ` + localMonth + ` FROM vlm_token_usage`)
	if err != nil {
		return nil, fmt.Errorf("failed to list the months of token usage: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var month string
		if err := rows.Scan(&month); err != nil {
			return nil, fmt.Errorf("failed to read a month of token usage: %w", err)
		}
		months = append(months, month)
	}
	return months, rows.Err()
}

// RemoveRecent takes a folder off the list of recent folders. The folder itself and
// everything known about its photos stay as they are.
func (s *SQLiteStore) RemoveRecent(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec("DELETE FROM recents WHERE path = ?", path)
	return err
}
