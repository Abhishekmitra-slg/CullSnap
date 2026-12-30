-- Database written by CullSnap v1.1.0 using its own internal/storage code (git worktree of the tag, its go.mod's modernc.org/sqlite; rows with no save method inserted by hand), dumped from sqlite_master and quote().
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
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/a.jpg', 'session-1', '2026-12-30 16:26:00.862568466 +0000 UTC m=+0.005729188');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/café.jpg', 'session-1', '2026-12-30 16:26:00.863295883 +0000 UTC m=+0.006456604');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/o''neill.jpg', 'session-2', '2026-12-30 16:26:00.863907416 +0000 UTC m=+0.007068136');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/trip', '2026-12-30 16:26:00.864373643 +0000 UTC m=+0.007534363');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/o''neill café', '2026-12-30 16:26:00.864975387 +0000 UTC m=+0.008136108');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/a.jpg', '2026-12-30 16:26:00.865721736 +0000 UTC m=+0.008882456');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/o''neill.jpg', '2026-12-30 16:26:00.866313107 +0000 UTC m=+0.009473828');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/a.jpg', 5, '2026-12-30 16:26:00.866803646 +0000 UTC m=+0.009964360');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/café.jpg', 3, '2026-12-30 16:26:00.867283638 +0000 UTC m=+0.010444357');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/o''neill.jpg', 1, '2026-12-30 16:26:00.867802565 +0000 UTC m=+0.010963279');
INSERT INTO app_config (key, value) VALUES ('sampleSetting', '42');
INSERT INTO app_config (key, value) VALUES ('sampleText', 'it''s a café');
