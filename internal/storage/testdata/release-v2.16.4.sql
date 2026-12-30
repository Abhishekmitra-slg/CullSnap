-- Database written by CullSnap v2.16.4 using its own internal/storage code (git worktree of the tag, its go.mod's modernc.org/sqlite; rows with no save method inserted by hand), dumped from sqlite_master and quote().
CREATE TABLE selections (
			path TEXT PRIMARY KEY,
			session_id TEXT,
			selected_at DATETIME
		);
CREATE TABLE recents (
			path TEXT PRIMARY KEY,
			accessed_at DATETIME
		);
CREATE TABLE exported (
			path TEXT PRIMARY KEY,
			exported_at DATETIME
		);
CREATE TABLE ratings (
			path TEXT PRIMARY KEY,
			rating INTEGER DEFAULT 0,
			updated_at DATETIME
		);
CREATE TABLE app_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE cloud_mirrors (
    provider_id  TEXT NOT NULL,
    album_id     TEXT NOT NULL,
    album_title  TEXT NOT NULL,
    local_path   TEXT NOT NULL,
    synced_at    DATETIME,
    PRIMARY KEY (provider_id, album_id)
);
CREATE TABLE cloud_media_meta (
    local_path        TEXT PRIMARY KEY,
    remote_id         TEXT NOT NULL,
    provider_id       TEXT NOT NULL,
    remote_updated_at DATETIME
);
CREATE TABLE ai_scores (
    photo_path TEXT PRIMARY KEY,
    overall_score REAL NOT NULL,
    face_count INTEGER NOT NULL DEFAULT 0,
    provider TEXT NOT NULL,
    scored_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
, aesthetic_score REAL NOT NULL DEFAULT 0, sharpness_score REAL NOT NULL DEFAULT 0, best_face_sharpness REAL NOT NULL DEFAULT 0, eye_openness REAL NOT NULL DEFAULT 0);
CREATE TABLE face_clusters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    folder_path TEXT NOT NULL,
    label TEXT NOT NULL,
    representative_path TEXT,
    photo_count INTEGER NOT NULL DEFAULT 0,
    hidden INTEGER NOT NULL DEFAULT 0
, centroid BLOB);
CREATE TABLE face_detections (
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
);
CREATE INDEX idx_face_detections_photo ON face_detections(photo_path);
CREATE INDEX idx_face_detections_cluster ON face_detections(cluster_id);
CREATE INDEX idx_face_clusters_folder ON face_clusters(folder_path);
CREATE INDEX idx_ai_scores_score ON ai_scores(overall_score);
CREATE TABLE scoring_plugins (
		photo_path TEXT NOT NULL,
		plugin_name TEXT NOT NULL,
		version TEXT,
		scored_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (photo_path, plugin_name)
	);
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/a.jpg', 'session-1', '2026-12-30 16:26:02.194783698 +0000 UTC m=+0.004545544');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/café.jpg', 'session-1', '2026-12-30 16:26:02.194815687 +0000 UTC m=+0.004577534');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/o''neill.jpg', 'session-2', '2026-12-30 16:26:02.194830109 +0000 UTC m=+0.004591955');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/trip', '2026-12-30 16:26:02.19484375 +0000 UTC m=+0.004605597');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/o''neill café', '2026-12-30 16:26:02.194921232 +0000 UTC m=+0.004683080');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/a.jpg', '2026-12-30 16:26:02.194966982 +0000 UTC m=+0.004728829');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/o''neill.jpg', '2026-12-30 16:26:02.194981903 +0000 UTC m=+0.004743752');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/a.jpg', 5, '2026-12-30 16:26:02.194993506 +0000 UTC m=+0.004755352');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/café.jpg', 3, '2026-12-30 16:26:02.195009635 +0000 UTC m=+0.004771481');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/o''neill.jpg', 1, '2026-12-30 16:26:02.195021696 +0000 UTC m=+0.004783545');
INSERT INTO app_config (key, value) VALUES ('sampleSetting', '42');
INSERT INTO app_config (key, value) VALUES ('sampleText', 'it''s a café');
INSERT INTO cloud_mirrors (provider_id, album_id, album_title, local_path, synced_at) VALUES ('google_drive', 'album-1', 'Trip ''café''', '/photos/mirror/album-1', '2026-12-30 16:26:02.195108936 +0000 UTC m=+0.004870788');
INSERT INTO cloud_media_meta (local_path, remote_id, provider_id, remote_updated_at) VALUES ('/photos/mirror/album-1/a.jpg', 'remote-1', 'google_drive', '2024-03-02 10:11:12 +0000 UTC');
INSERT INTO ai_scores (photo_path, overall_score, face_count, provider, scored_at, aesthetic_score, sharpness_score, best_face_sharpness, eye_openness) VALUES ('/photos/trip/a.jpg', 0.82, 1, 'local', '2026-12-30 16:26:02.195152891 +0000 UTC m=+0.004914746', 0.7, 0.9, 0.75, 1.0);
INSERT INTO ai_scores (photo_path, overall_score, face_count, provider, scored_at, aesthetic_score, sharpness_score, best_face_sharpness, eye_openness) VALUES ('/photos/trip/café.jpg', 0.5, 0, 'local', '2026-12-30 16:26:02.195183163 +0000 UTC m=+0.004945017', 0.0, 0.5, 0.0, 0.0);
INSERT INTO ai_scores (photo_path, overall_score, face_count, provider, scored_at, aesthetic_score, sharpness_score, best_face_sharpness, eye_openness) VALUES ('/photos/trip/o''neill.jpg', 0.25, 2, 'local', '2026-12-30 16:26:02.195205024 +0000 UTC m=+0.004966878', 0.25, 0.0, 0.0, 0.0);
INSERT INTO face_clusters (id, folder_path, label, representative_path, photo_count, hidden, centroid) VALUES (1, '/photos/trip', 'Zoë O''Test', '/photos/trip/a.jpg', 2, 0, NULL);
INSERT INTO face_clusters (id, folder_path, label, representative_path, photo_count, hidden, centroid) VALUES (2, '/photos/trip', 'Person 2', '/photos/trip/o''neill.jpg', 1, 1, NULL);
INSERT INTO face_detections (id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding) VALUES (1, '/photos/trip/a.jpg', 1, 1, 2, 30, 40, 0.75, 1, 0.5, 0.99, X'0001027F80FF');
INSERT INTO face_detections (id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding) VALUES (2, '/photos/trip/café.jpg', 1, 5, 6, 7, 8, 0.0, 0, 0.0, 0.8, X'270022');
INSERT INTO face_detections (id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding) VALUES (3, '/photos/trip/o''neill.jpg', 2, 9, 10, 11, 12, 0.0, 0, 0.0, 0.7, X'09090909');
INSERT INTO face_detections (id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding) VALUES (4, '/photos/trip/o''neill.jpg', NULL, 13, 14, 15, 16, 0.0, 0, 0.0, 0.6, NULL);
INSERT INTO face_detections (id, photo_path, cluster_id, bbox_x, bbox_y, bbox_w, bbox_h, eye_sharpness, eyes_open, expression, confidence, embedding) VALUES (5, '/photos/trip/a.jpg', 999, 21, 22, 23, 24, 0.0, 0, 0.0, 0.9, X'DEADBEEF');
INSERT INTO scoring_plugins (photo_path, plugin_name, version, scored_at) VALUES ('/photos/trip/a.jpg', 'NIMA', '1.0', '2026-12-30 16:26:02');
INSERT INTO scoring_plugins (photo_path, plugin_name, version, scored_at) VALUES ('/photos/trip/café.jpg', 'NIMA', '1.0', '2026-12-30 16:26:02');
INSERT INTO scoring_plugins (photo_path, plugin_name, version, scored_at) VALUES ('/photos/trip/a.jpg', 'face-detector', '1.0', '2026-12-30 16:26:02');
INSERT INTO scoring_plugins (photo_path, plugin_name, version, scored_at) VALUES ('/photos/trip/a.jpg', 'sharpness', '1.0', '2026-12-30 16:26:02');
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence (name, seq) VALUES ('face_clusters', 3);
INSERT INTO sqlite_sequence (name, seq) VALUES ('face_detections', 5);
