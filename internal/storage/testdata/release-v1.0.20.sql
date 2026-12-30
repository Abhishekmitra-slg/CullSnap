-- Database written by CullSnap v1.0.20 using its own internal/storage code (git worktree of the tag, its go.mod's modernc.org/sqlite; rows with no save method inserted by hand), dumped from sqlite_master and quote().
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
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/a.jpg', 'session-1', '2026-12-30 16:26:00.461203633 +0000 UTC m=+0.004912062');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/café.jpg', 'session-1', '2026-12-30 16:26:00.461915452 +0000 UTC m=+0.005623892');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/o''neill.jpg', 'session-2', '2026-12-30 16:26:00.462506071 +0000 UTC m=+0.006214506');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/trip', '2026-12-30 16:26:00.4634349 +0000 UTC m=+0.007143335');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/o''neill café', '2026-12-30 16:26:00.464204855 +0000 UTC m=+0.007913283');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/a.jpg', '2026-12-30 16:26:00.465004131 +0000 UTC m=+0.008712561');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/o''neill.jpg', '2026-12-30 16:26:00.465592702 +0000 UTC m=+0.009301138');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/a.jpg', 5, '2026-12-30 16:26:00.466235882 +0000 UTC m=+0.009944319');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/café.jpg', 3, '2026-12-30 16:26:00.466752419 +0000 UTC m=+0.010460848');
INSERT INTO ratings (path, rating, updated_at) VALUES ('/photos/trip/o''neill.jpg', 1, '2026-12-30 16:26:00.467218433 +0000 UTC m=+0.010926866');
