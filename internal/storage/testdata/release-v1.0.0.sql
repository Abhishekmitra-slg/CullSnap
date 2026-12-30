-- Database written by CullSnap v1.0.0 using its own internal/storage code (git worktree of the tag, its go.mod's modernc.org/sqlite; rows with no save method inserted by hand), dumped from sqlite_master and quote().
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
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/a.jpg', 'session-1', '2026-12-30 16:26:00.058176164 +0000 UTC m=+0.004580367');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/café.jpg', 'session-1', '2026-12-30 16:26:00.058816247 +0000 UTC m=+0.005220443');
INSERT INTO selections (path, session_id, selected_at) VALUES ('/photos/trip/o''neill.jpg', 'session-2', '2026-12-30 16:26:00.059422602 +0000 UTC m=+0.005826804');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/trip', '2026-12-30 16:26:00.060082401 +0000 UTC m=+0.006486605');
INSERT INTO recents (path, accessed_at) VALUES ('/photos/o''neill café', '2026-12-30 16:26:00.060897481 +0000 UTC m=+0.007301671');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/a.jpg', '2026-12-30 16:26:00.06160692 +0000 UTC m=+0.008011109');
INSERT INTO exported (path, exported_at) VALUES ('/photos/trip/o''neill.jpg', '2026-12-30 16:26:00.062162328 +0000 UTC m=+0.008566523');
