package app

import "cullsnap/internal/storage"

// testJournal records one batch of duplicate moves, as a move that was made in an
// earlier session.
type testJournal struct {
	store *storage.SQLiteStore
	dir   string
}

// RecordMove implements filemove.Journal.
func (j *testJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	return j.store.RecordMove(actor(j.store), storage.MoveDuplicate, 1, j.dir, originalPath, movedPath, size)
}

// ForgetMove implements filemove.Journal.
func (j *testJournal) ForgetMove(id int64) error {
	return j.store.EndMove(actor(j.store), id, storage.NotMoved, "")
}
