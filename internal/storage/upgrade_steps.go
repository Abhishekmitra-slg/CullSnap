package storage

import (
	"database/sql"
	"fmt"
)

// upgradeSteps brings a database to the current layout. The number of a step is
// its position, starting at 1, and is stored in the database as user_version.
//
// Only ever append to this list. Never edit, reorder or remove a step: databases
// that have already run it will not run it again. A step may only add tables,
// columns or indexes. Released versions such as v2.16.4 do not check the version
// and must still be able to open the file.
var upgradeSteps = []upgradeStep{
	{name: "create the first numbered layout", apply: createBaseline},
	{name: "notice when a different photo has the same name", apply: addScoredFileState},
	{name: "stop describing a photo that always fails", apply: addDescribeFailures},
	{name: "add the moves of imported photos", apply: createImportMoves},
	{name: "add the reject flag", apply: createRejected},
	{name: "tell moved rejects from moved duplicates", apply: addMoveKind},
	{name: "remember capture times and sizes", apply: createPhotoInfo},
	{name: "remember what the rating files said", apply: createRatingSidecars},
	{name: "remember groups of similar shots", apply: createSimilarGroups},
	{name: "remember what recent folders hold", apply: createRecentShoots},
	{name: "add the AI providers and what they were used for", apply: createAIProviders},
	{name: "remember what the eye check saw", apply: addEyeBlink},
	{name: "remember why a similar shot is suggested", apply: addSimilarReason},
	{name: "record who did what on a photo", apply: createRecord},
	{name: "keep what assistants suggest", apply: createAgentTables},
	{name: "add the programs the person lets in", apply: createConnections},
	{name: "notice when a found assistant was updated", apply: addAgentProgramState},
	{name: "remember merges of people so they can be undone", apply: createFaceMerges},
}

// createBaseline creates the layout that existed before upgrades were numbered.
// Older databases have any part of it, so everything here skips what is there.
func createBaseline(tx *sql.Tx) error {
	queries := []string{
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
		`CREATE TABLE IF NOT EXISTS vlm_scores (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			photo_path TEXT NOT NULL UNIQUE,
			folder_path TEXT NOT NULL,
			aesthetic REAL NOT NULL DEFAULT 0,
			composition REAL NOT NULL DEFAULT 0,
			expression REAL NOT NULL DEFAULT 0,
			technical_quality REAL NOT NULL DEFAULT 0,
			scene_type TEXT NOT NULL DEFAULT '',
			issues TEXT NOT NULL DEFAULT '',
			explanation TEXT NOT NULL DEFAULT '',
			tokens_used INTEGER NOT NULL DEFAULT 0,
			model_name TEXT NOT NULL DEFAULT '',
			model_variant TEXT NOT NULL DEFAULT '',
			backend TEXT NOT NULL DEFAULT '',
			prompt_version INTEGER NOT NULL DEFAULT 0,
			custom_instructions_hash TEXT NOT NULL DEFAULT '',
			scored_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS vlm_rankings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			folder_path TEXT NOT NULL,
			group_label TEXT NOT NULL,
			photo_path TEXT NOT NULL,
			rank INTEGER NOT NULL,
			relative_score REAL NOT NULL DEFAULT 0,
			notes TEXT NOT NULL DEFAULT '',
			tokens_used INTEGER NOT NULL DEFAULT 0,
			model_name TEXT NOT NULL DEFAULT '',
			prompt_version INTEGER NOT NULL DEFAULT 0,
			custom_instructions_hash TEXT NOT NULL DEFAULT '',
			ranked_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(folder_path, group_label, photo_path)
		);`,
		`CREATE TABLE IF NOT EXISTS vlm_ranking_groups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			folder_path TEXT NOT NULL,
			group_label TEXT NOT NULL,
			photo_count INTEGER NOT NULL DEFAULT 0,
			explanation TEXT NOT NULL DEFAULT '',
			model_name TEXT NOT NULL DEFAULT '',
			prompt_version INTEGER NOT NULL DEFAULT 0,
			custom_instructions_hash TEXT NOT NULL DEFAULT '',
			ranked_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(folder_path, group_label)
		);`,
		`CREATE TABLE IF NOT EXISTS vlm_token_usage (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			provider TEXT NOT NULL DEFAULT '',
			folder_path TEXT NOT NULL DEFAULT '',
			stage TEXT NOT NULL DEFAULT '',
			tokens_input INTEGER NOT NULL DEFAULT 0,
			tokens_output INTEGER NOT NULL DEFAULT 0,
			photo_count INTEGER NOT NULL DEFAULT 0,
			recorded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS duplicate_moves (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			batch_id INTEGER NOT NULL,
			folder_path TEXT NOT NULL,
			original_path TEXT NOT NULL,
			moved_path TEXT NOT NULL,
			size INTEGER NOT NULL,
			moved_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE INDEX IF NOT EXISTS idx_duplicate_moves_folder ON duplicate_moves(folder_path);`,
		`CREATE INDEX IF NOT EXISTS idx_vlm_scores_folder ON vlm_scores(folder_path);`,
		`CREATE INDEX IF NOT EXISTS idx_vlm_scores_prompt_ver ON vlm_scores(prompt_version);`,
		`CREATE INDEX IF NOT EXISTS idx_vlm_rankings_folder ON vlm_rankings(folder_path);`,
		`CREATE INDEX IF NOT EXISTS idx_vlm_token_usage_provider ON vlm_token_usage(provider);`,
	}

	for _, query := range queries {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to create schema: %w", err)
		}
	}

	columns := []struct{ table, column, definition string }{
		{"ai_scores", "aesthetic_score", "REAL NOT NULL DEFAULT 0"},
		{"ai_scores", "sharpness_score", "REAL NOT NULL DEFAULT 0"},
		{"ai_scores", "best_face_sharpness", "REAL NOT NULL DEFAULT 0"},
		{"ai_scores", "eye_openness", "REAL NOT NULL DEFAULT 0"},
		{"face_clusters", "centroid", "BLOB"},
		// custom_instructions_hash columns for VLM cache invalidation (#114).
		// Default '' matches the sentinel returned by vlm.HashCustomInstructions("")
		// so legacy rows remain valid when the user has no custom instructions set.
		{"vlm_scores", "custom_instructions_hash", "TEXT NOT NULL DEFAULT ''"},
		{"vlm_rankings", "custom_instructions_hash", "TEXT NOT NULL DEFAULT ''"},
		{"vlm_ranking_groups", "custom_instructions_hash", "TEXT NOT NULL DEFAULT ''"},
		// Lets an interrupted undo of Find Duplicates continue with the same names.
		{"duplicate_moves", "restore_path", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, c := range columns {
		if err := addColumnIfMissing(tx, c.table, c.column, c.definition); err != nil {
			return err
		}
	}

	// Create scoring_plugins table for per-plugin score provenance.
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS scoring_plugins (
		photo_path TEXT NOT NULL,
		plugin_name TEXT NOT NULL,
		version TEXT,
		scored_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (photo_path, plugin_name)
	)`); err != nil {
		return fmt.Errorf("failed to create scoring_plugins table: %w", err)
	}
	return nil
}

// addScoredFileState stores the size and date of the file that a score belongs to.
// Earlier scores keep 0 until their photo is analysed again.
func addScoredFileState(tx *sql.Tx) error {
	for _, column := range []string{"file_size", "file_modified"} {
		if err := addColumnIfMissing(tx, "ai_scores", column, "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	return nil
}

// addDescribeFailures counts how often a photo could not be described, so that one
// that always fails is not tried forever.
func addDescribeFailures(tx *sql.Tx) error {
	return addColumnIfMissing(tx, "ai_scores", "describe_failures", "INTEGER NOT NULL DEFAULT 0")
}

// createImportMoves adds the table for the moves of device folders out of the
// cache. AUTOINCREMENT keeps ids unique, and with them the names of unfinished
// copies.
func createImportMoves(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS import_moves (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		state TEXT NOT NULL,
		source_dir TEXT NOT NULL,
		target_dir TEXT NOT NULL
	)`)
	return err
}

// createRejected adds the table of rejected photos. It is separate from
// selections, so that older versions, which know nothing about rejects, keep
// reading their picks unchanged.
func createRejected(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS rejected (
		path TEXT PRIMARY KEY,
		rejected_at DATETIME
	)`)
	return err
}

// addMoveKind says why a file was moved, so that undoing duplicates never brings
// rejects back. Older versions record duplicates without it, which the default
// covers.
func addMoveKind(tx *sql.Tx) error {
	return addColumnIfMissing(tx, "duplicate_moves", "kind", "TEXT NOT NULL DEFAULT 'duplicate'")
}

// createPhotoInfo creates the table of what was read from photo files.
func createPhotoInfo(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS photo_info (
		photo_path TEXT PRIMARY KEY,
		file_size INTEGER NOT NULL,
		file_modified INTEGER NOT NULL,
		taken_at TEXT NOT NULL DEFAULT '',
		width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0,
		orientation INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

// addColumnIfMissing adds a column unless the table already has it. SQLite has
// no ADD COLUMN IF NOT EXISTS. The arguments go into the statement as they are,
// so they must be constants from this package.
func addColumnIfMissing(tx *sql.Tx, table, column, definition string) error {
	var found int
	err := tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ? COLLATE NOCASE",
		table, column).Scan(&found)
	if err != nil {
		return fmt.Errorf("failed to look up column %s.%s: %w", table, column, err)
	}
	if found > 0 {
		return nil
	}
	if _, err := tx.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition); err != nil {
		return fmt.Errorf("failed to add column %s.%s: %w", table, column, err)
	}
	return nil
}

func createRatingSidecars(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS rating_sidecars (
		photo_path TEXT PRIMARY KEY,
		sidecar_path TEXT NOT NULL DEFAULT '',
		rating INTEGER NOT NULL,
		file_size INTEGER NOT NULL DEFAULT 0,
		file_modified INTEGER NOT NULL DEFAULT 0,
		problem TEXT NOT NULL DEFAULT ''
	)`)
	return err
}

// createSimilarGroups adds the table that keeps what a search for similar shots
// found, so that the groups are there again without a new search.
func createSimilarGroups(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS similar_groups (
		folder_path TEXT NOT NULL,
		group_no INTEGER NOT NULL,
		photo_path TEXT NOT NULL,
		keep INTEGER NOT NULL DEFAULT 0,
		file_size INTEGER NOT NULL DEFAULT 0,
		file_modified INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (folder_path, photo_path)
	)`)
	return err
}

// createRecentShoots keeps what a folder held when it was last read, so that the
// welcome view can describe recent folders without listing them: their drive can
// be asleep or unplugged. It is a table of its own because AddRecent replaces the
// row of a folder, and older versions would clear added columns that way.
func createRecentShoots(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS recent_shoots (
		path TEXT PRIMARY KEY,
		photo_count INTEGER NOT NULL,
		first_taken INTEGER NOT NULL DEFAULT 0,
		cover_path TEXT NOT NULL DEFAULT '',
		cover_modified INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

// createAIProviders adds the providers that the person has a key for, and the
// record of what was spent on them. The record stays when a provider is removed.
// Times are Unix seconds. Costs and prices are billionths of a US dollar.
func createAIProviders(tx *sql.Tx) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS ai_providers (
			id TEXT PRIMARY KEY,
			profile TEXT NOT NULL,
			name TEXT NOT NULL,
			base_url TEXT NOT NULL,
			plain_http INTEGER NOT NULL DEFAULT 0,
			auth TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			key_hint TEXT NOT NULL DEFAULT '',
			price_in INTEGER NOT NULL DEFAULT -1,
			price_out INTEGER NOT NULL DEFAULT -1,
			price_source TEXT NOT NULL DEFAULT '',
			price_date TEXT NOT NULL DEFAULT '',
			limit_cost INTEGER NOT NULL DEFAULT 5000000000,
			limit_tokens INTEGER NOT NULL DEFAULT 2000000,
			probe TEXT NOT NULL DEFAULT '',
			consent TEXT NOT NULL DEFAULT '',
			revision INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ai_usage (
			run_id TEXT NOT NULL,
			stage TEXT NOT NULL,
			month TEXT NOT NULL,
			provider_id TEXT NOT NULL,
			provider_name TEXT NOT NULL,
			model TEXT NOT NULL,
			priced INTEGER NOT NULL,
			requests INTEGER NOT NULL DEFAULT 0,
			photos INTEGER NOT NULL DEFAULT 0,
			input_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			cost INTEGER NOT NULL DEFAULT 0,
			reserved_cost INTEGER NOT NULL DEFAULT 0,
			reserved_tokens INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (run_id, stage, month)
		)`,
		`CREATE INDEX IF NOT EXISTS ai_usage_month ON ai_usage (provider_id, month)`,
	}
	for _, query := range queries {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to create the AI provider tables: %w", err)
		}
	}
	return nil
}

// addEyeBlink keeps what the eye check saw of each face. Faces that are there
// already were not checked.
func addEyeBlink(tx *sql.Tx) error {
	return addColumnIfMissing(tx, "face_detections", "eye_blink", "REAL NOT NULL DEFAULT -2")
}

// addSimilarReason keeps why the search would keep a photo of a group, and
// whether the person has chosen which photos of the group stay. Groups that are
// stored already suggest nothing until the next search. Whether the person chose
// in them was not recorded, so all count as chosen: a mark may then keep more of
// their photos, but can never take back a Keep.
func addSimilarReason(tx *sql.Tx) error {
	if err := addColumnIfMissing(tx, "similar_groups", "reason", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "similar_groups", "chosen", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE similar_groups SET chosen = 1"); err != nil {
		return fmt.Errorf("failed to keep the choices made in stored groups: %w", err)
	}
	return nil
}

// createRecord adds the record of who made each result, which internal/trace
// writes. The tables have no foreign keys: released versions open the file too,
// and the history is cut at its old end. They write with INSERT OR REPLACE,
// which sets the new columns back to 0, so a result they made never keeps a
// wrong maker.
func createRecord(tx *sql.Tx) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS ai_sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL,
			ref TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			sends_to TEXT NOT NULL DEFAULT '',
			UNIQUE (kind, ref, name, model, sends_to)
		)`,
		`CREATE TABLE IF NOT EXISTS ai_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id INTEGER NOT NULL,
			kind TEXT NOT NULL,
			dir TEXT NOT NULL DEFAULT '',
			part_of INTEGER NOT NULL DEFAULT 0,
			asked_by INTEGER NOT NULL DEFAULT 0,
			ledger_run TEXT NOT NULL DEFAULT '',
			started_at INTEGER NOT NULL,
			ended_at INTEGER NOT NULL DEFAULT 0,
			outcome TEXT NOT NULL DEFAULT '',
			photos INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_ai_runs_started ON ai_runs (started_at)`,
		`CREATE INDEX IF NOT EXISTS idx_ai_runs_ledger ON ai_runs (ledger_run) WHERE ledger_run <> ''`,
		`CREATE TABLE IF NOT EXISTS history_photos (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT NOT NULL,
			gone INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_history_photos_path ON history_photos (path) WHERE gone = 0`,
		`CREATE TABLE IF NOT EXISTS photo_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			at INTEGER NOT NULL,
			photo_id INTEGER NOT NULL,
			source_id INTEGER NOT NULL,
			run_id INTEGER NOT NULL DEFAULT 0,
			action TEXT NOT NULL,
			value TEXT NOT NULL DEFAULT '',
			was TEXT NOT NULL DEFAULT '',
			was_source INTEGER NOT NULL DEFAULT 0,
			was_approved INTEGER NOT NULL DEFAULT 0,
			answers INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_photo_history_photo ON photo_history (photo_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_photo_history_run ON photo_history (run_id) WHERE run_id > 0`,
	}
	for _, query := range queries {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to create the record tables: %w", err)
		}
	}

	const maker = "INTEGER NOT NULL DEFAULT 0"
	for _, table := range []string{
		"ai_scores", "face_detections", "face_clusters", "vlm_scores", "vlm_rankings", "vlm_ranking_groups",
		"selections", "rejected", "ratings",
	} {
		if err := addColumnIfMissing(tx, table, "source_id", maker); err != nil {
			return err
		}
	}
	// A mark's source is who proposed its value. approved says that the person
	// applied the proposal.
	for _, table := range []string{"selections", "rejected", "ratings"} {
		if err := addColumnIfMissing(tx, table, "approved", maker); err != nil {
			return err
		}
	}
	return nil
}

// createAgentTables adds what is stored about assistants (design-agents.md,
// section 12). Nothing writes agents, agent_turns or agent_actions yet.
func createAgentTables(tx *sql.Tx) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS agents (
			id TEXT PRIMARY KEY,
			source TEXT NOT NULL,
			path TEXT NOT NULL DEFAULT '',
			args TEXT NOT NULL DEFAULT '[]',
			version TEXT NOT NULL DEFAULT '',
			file_size INTEGER NOT NULL DEFAULT 0,
			file_modified INTEGER NOT NULL DEFAULT 0,
			file_sha256 TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			agreement_version TEXT NOT NULL DEFAULT '',
			agreement_at INTEGER NOT NULL DEFAULT 0,
			consent_version INTEGER NOT NULL DEFAULT 0,
			added_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS agent_turns (
			run_id INTEGER PRIMARY KEY,
			calls INTEGER NOT NULL DEFAULT 0,
			pictures INTEGER NOT NULL DEFAULT 0,
			tokens_in INTEGER,
			tokens_out INTEGER,
			tokens_total INTEGER,
			cost_amount REAL,
			cost_currency TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS agent_actions (
			id INTEGER PRIMARY KEY,
			run_id INTEGER NOT NULL,
			at INTEGER NOT NULL,
			action TEXT NOT NULL,
			decision TEXT NOT NULL,
			photos INTEGER NOT NULL DEFAULT 0,
			result TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_actions_run ON agent_actions (run_id)`,
		// How much each maker has suggested a day. It only rises, so that nothing
		// the maker or the person does afterwards gives the day's room back.
		`CREATE TABLE IF NOT EXISTS agent_days (
			kind TEXT NOT NULL,
			ref TEXT NOT NULL,
			day INTEGER NOT NULL,
			suggested INTEGER NOT NULL,
			PRIMARY KEY (kind, ref, day)
		)`,
		`CREATE TABLE IF NOT EXISTS agent_suggestions (
			run_id INTEGER NOT NULL,
			path TEXT NOT NULL,
			at INTEGER NOT NULL,
			history_id INTEGER NOT NULL DEFAULT 0,
			set_flag INTEGER NOT NULL,
			flag_from TEXT NOT NULL,
			flag_to TEXT NOT NULL,
			set_stars INTEGER NOT NULL,
			stars_from INTEGER NOT NULL,
			stars_to INTEGER NOT NULL,
			keep INTEGER,
			file_size INTEGER NOT NULL,
			file_modified INTEGER NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			choice TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT 'open',
			PRIMARY KEY (run_id, path)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_suggestions_path ON agent_suggestions (path)`,
	}
	for _, query := range queries {
		if _, err := tx.Exec(query); err != nil {
			return fmt.Errorf("failed to create the assistant tables: %w", err)
		}
	}
	return nil
}

// addAgentProgramState keeps the size and date of the program of an assistant the
// person installed themselves, as it was when they added it.
func addAgentProgramState(tx *sql.Tx) error {
	for _, column := range []string{"program_size", "program_modified"} {
		if err := addColumnIfMissing(tx, "agents", column, "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("failed to extend the assistant table: %w", err)
		}
	}
	return nil
}

// createFaceMerges keeps what a merge of two people deleted. The faces are the
// ids of the ones that moved, as a JSON list.
func createFaceMerges(tx *sql.Tx) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS face_merges (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		folder_path TEXT NOT NULL,
		target_id INTEGER NOT NULL,
		source_id INTEGER NOT NULL,
		label TEXT NOT NULL,
		hidden INTEGER NOT NULL,
		representative_path TEXT,
		photo_count INTEGER NOT NULL,
		source_run INTEGER NOT NULL,
		faces TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("failed to create the table of merges: %w", err)
	}
	return nil
}
