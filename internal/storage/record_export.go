package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
)

// RecordRow is one line of the record with everything it points to, for a
// copy that stands on its own.
type RecordRow struct {
	ID int64
	At int64 // Unix milliseconds
	// Path of the photo, "" for a line about a folder.
	Path string
	// Folder of the run, "" for what the person did by hand.
	Folder             string
	Action, Value, Was string
	// By and WasBy are empty where no maker is recorded.
	By, WasBy trace.Source
}

// RecordRows returns the lines of the record after the line with the id after,
// oldest first, at most limit of them. It is read in parts so that a long record
// does not keep anything else from writing.
func (s *SQLiteStore) RecordRows(after int64, limit int) (lines []RecordRow, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT h.id, h.at, COALESCE(p.path, ''), COALESCE(r.dir, ''), h.action, h.value, h.was,
			COALESCE(s.kind, ''), COALESCE(s.name, ''), COALESCE(s.model, ''), COALESCE(s.sends_to, ''),
			COALESCE(w.kind, ''), COALESCE(w.name, ''), COALESCE(w.model, '')
		FROM photo_history h
		LEFT JOIN history_photos p ON p.id = h.photo_id
		LEFT JOIN ai_runs r ON r.id = h.run_id
		LEFT JOIN ai_sources s ON s.id = h.source_id
		LEFT JOIN ai_sources w ON w.id = h.was_source
		WHERE h.id > ? ORDER BY h.id LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to read the record: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	for rows.Next() {
		var line RecordRow
		if err := rows.Scan(&line.ID, &line.At, &line.Path, &line.Folder, &line.Action, &line.Value, &line.Was,
			&line.By.Kind, &line.By.Name, &line.By.Model, &line.By.SendsTo,
			&line.WasBy.Kind, &line.WasBy.Name, &line.WasBy.Model); err != nil {
			return nil, fmt.Errorf("failed to read a line of the record: %w", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the record: %w", err)
	}
	logger.Log.Debug("storage: read lines of the record", "after", after, "lines", len(lines))
	return lines, nil
}
