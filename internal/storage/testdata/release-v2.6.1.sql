-- Database written by CullSnap v2.6.1 using its own internal/storage code (git worktree of the tag, its go.mod's modernc.org/sqlite; rows with no save method inserted by hand), dumped from sqlite_master and quote().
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
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/a.jpg', 'session-1', '2026-12-30 16:26:01.287813484 +0000 UTC m=+0.016376342');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/café.jpg', 'session-1', '2026-12-30 16:26:01.288428569 +0000 UTC m=+0.016991431');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/o''neill.jpg', 'session-2', '2026-12-30 16:26:01.28887276 +0000 UTC m=+0.017435618');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/trip', '2026-12-30 16:26:01.289273977 +0000 UTC m=+0.017836839');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/o''neill café', '2026-12-30 16:26:01.289892908 +0000 UTC m=+0.018455770');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/a.jpg', '2026-12-30 16:26:01.290684244 +0000 UTC m=+0.019247110');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/o''neill.jpg', '2026-12-30 16:26:01.291253069 +0000 UTC m=+0.019815931');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/a.jpg', 5, '2026-12-30 16:26:01.292025658 +0000 UTC m=+0.020588524');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/café.jpg', 3, '2026-12-30 16:26:01.292637222 +0000 UTC m=+0.021200086');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/o''neill.jpg', 1, '2026-12-30 16:26:01.293112454 +0000 UTC m=+0.021675312');
INSERT INTO app_config (key, value) VALUES ('sampleSetting', '42');
INSERT INTO app_config (key, value) VALUES ('sampleText', 'it''s a café');
INSERT INTO cloud_mirrors (provider_id, album_id, album_title, local_path, synced_at) VALUES ('google_drive', 'album-1', 'Trip ''café''', '/photos/mirror/album-1', '2026-12-30 16:26:01.294542184 +0000 UTC m=+0.023105042');
INSERT INTO cloud_media_meta (local_path, remote_id, provider_id, remote_updated_at) VALUES ('/photos/mirror/album-1/a.jpg', 'remote-1', 'google_drive', '2024-03-02 10:11:12 +0000 UTC');
