package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// The reasons a merge can't be taken back. Their words are shown to the person.
var (
	ErrNoMerge      = errors.New("there is no merge to undo")
	ErrLaterMerge   = errors.New("undo the later merge of this person first")
	ErrMergeIsStale = errors.New("the faces of this merge have changed, so it can't be undone")
)

// rememberMerge keeps what the merge of source into target is about to delete.
func rememberMerge(tx *sql.Tx, folderPath string, sourceID, targetID int64) error {
	var faces []int64
	rows, err := tx.Query(`SELECT id FROM face_detections WHERE cluster_id = ?`, sourceID)
	if err != nil {
		return fmt.Errorf("failed to read the faces to merge: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("failed to read a face to merge: %w", err)
		}
		faces = append(faces, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read the faces to merge: %w", err)
	}
	list, err := json.Marshal(faces)
	if err != nil {
		return fmt.Errorf("failed to list the faces to merge: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO face_merges (folder_path, target_id, source_id, label, hidden, representative_path, photo_count, source_run, faces)
		SELECT ?, ?, id, label, hidden, representative_path, photo_count, source_id, ? FROM face_clusters WHERE id = ?`,
		folderPath, targetID, string(list), sourceID); err != nil {
		return fmt.Errorf("failed to remember the merge: %w", err)
	}
	return nil
}

// UndoFaceMerge takes back the latest merge into a person: the other one is made
// again and gets its faces back. It returns the folder of the two.
func (s *SQLiteStore) UndoFaceMerge(by trace.By, targetID int64) (string, error) {
	var folderPath string
	err := s.record(by, func(tx *sql.Tx) error {
		var id, sourceID int64
		var label, list, into string
		var hidden bool
		var photos, run int64
		var picture sql.NullString
		err := tx.QueryRow(`SELECT id, folder_path, source_id, label, hidden, representative_path, photo_count, source_run, faces
			FROM face_merges WHERE target_id = ? ORDER BY id DESC LIMIT 1`, targetID,
		).Scan(&id, &folderPath, &sourceID, &label, &hidden, &picture, &photos, &run, &list)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoMerge
		}
		if err != nil {
			return fmt.Errorf("failed to read the merge: %w", err)
		}
		// A later merge that took the person elsewhere has moved the faces on.
		var later int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM face_merges WHERE id > ? AND source_id = ?`, id, targetID).Scan(&later); err != nil {
			return fmt.Errorf("failed to look for a later merge: %w", err)
		}
		if later > 0 {
			return ErrLaterMerge
		}
		if err := tx.QueryRow(`SELECT label FROM face_clusters WHERE id = ?`, targetID).Scan(&into); err != nil {
			return ErrMergeIsStale
		}
		var faces []int64
		if err := json.Unmarshal([]byte(list), &faces); err != nil {
			return fmt.Errorf("failed to read the faces of the merge: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO face_clusters (id, folder_path, label, representative_path, photo_count, hidden, source_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, sourceID, folderPath, label, picture, photos, hidden, run); err != nil {
			return fmt.Errorf("failed to make the person again: %w", err)
		}
		var moved int64
		for _, face := range faces {
			result, err := tx.Exec(`UPDATE face_detections SET cluster_id = ? WHERE id = ? AND cluster_id = ?`, sourceID, face, targetID)
			if err != nil {
				return fmt.Errorf("failed to move a face back: %w", err)
			}
			n, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("failed to move a face back: %w", err)
			}
			moved += n
		}
		if moved == 0 {
			return ErrMergeIsStale
		}
		// A merge adds the counts, so taking it back subtracts the same.
		for _, query := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE face_clusters SET photo_count = MAX(photo_count - ?, 0) WHERE id = ?`, []any{photos, targetID}},
			{`DELETE FROM face_merges WHERE id = ?`, []any{id}},
		} {
			if _, err := tx.Exec(query.sql, query.args...); err != nil {
				return fmt.Errorf("failed to undo the merge: %w", err)
			}
		}
		return recordPeople(tx, by, folderPath, trace.PeopleValue("unmerged", label), into)
	})
	if err != nil {
		return "", fmt.Errorf("failed to undo the merge: %w", err)
	}
	return folderPath, nil
}

// LatestFaceMerge returns the merge of a folder that can be taken back first:
// the person it went into, and what the other one was called. into is 0 if
// there is none.
func (s *SQLiteStore) LatestFaceMerge(folderPath string) (into int64, label string, err error) {
	err = s.db.QueryRow(`SELECT target_id, label FROM face_merges WHERE folder_path = ? ORDER BY id DESC LIMIT 1`,
		folderPath).Scan(&into, &label)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("failed to read the latest merge: %w", err)
	}
	return into, label, nil
}
