package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
)

// HistoryRow is one line of the record about a photo, with who it was.
type HistoryRow struct {
	// ID orders the lines: the clock of a computer can jump.
	ID     int64
	At     int64 // Unix milliseconds
	Action trace.Action
	Value  string
	Source trace.Source
}

// AIHistory returns what CullSnap's models, providers, assistants and connected
// programs did to the photo at path, newest first: at most limit lines, and with
// before above 0 only those older than that line. What was deleted of their
// results is part of it, whoever deleted it. The person's own marks and moves are
// not.
func (s *SQLiteStore) AIHistory(path string, before int64, limit int) (lines []HistoryRow, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT h.id, h.at, h.action, h.value, s.kind, s.ref, s.name, s.model, s.sends_to
		FROM history_photos p
		JOIN photo_history h ON h.photo_id = p.id
		JOIN ai_sources s ON s.id = h.source_id
		WHERE p.path = ? AND p.gone = 0 AND (? <= 0 OR h.id < ?)
			AND (s.kind IN (?, ?, ?, ?) OR (h.action = ? AND h.value NOT LIKE ?))
		ORDER BY h.id DESC LIMIT ?`,
		path, before, before,
		string(trace.KindOwn), string(trace.KindProvider), string(trace.KindAssistant), string(trace.KindConnection),
		string(trace.ActionCleared), "what="+string(trace.WhatMarks)+" %", limit)
	if err != nil {
		return nil, fmt.Errorf("failed to read the record of a photo: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	for rows.Next() {
		var line HistoryRow
		if err := rows.Scan(&line.ID, &line.At, &line.Action, &line.Value, &line.Source.Kind, &line.Source.Ref,
			&line.Source.Name, &line.Source.Model, &line.Source.SendsTo); err != nil {
			return nil, fmt.Errorf("failed to read a line of the record: %w", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the record of a photo: %w", err)
	}
	return lines, nil
}

// ResultSources returns who made the scores and the description that are stored
// for the photo at path now. A source is nil where there is no such result, or
// where it was made before the record.
func (s *SQLiteStore) ResultSources(path string) (measured, described *trace.Source, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	read := func(query string) (*trace.Source, error) {
		var source trace.Source
		err := s.db.QueryRow(query, path).Scan(&source.Kind, &source.Ref, &source.Name, &source.Model, &source.SendsTo)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read who made a result: %w", err)
		}
		return &source, nil
	}
	const columns = `SELECT s.kind, s.ref, s.name, s.model, s.sends_to FROM ai_sources s `
	if measured, err = read(columns + `JOIN ai_scores r ON r.source_id = s.id WHERE r.photo_path = ?`); err != nil {
		return nil, nil, err
	}
	if described, err = read(columns + `JOIN vlm_scores r ON r.source_id = s.id WHERE r.photo_path = ?`); err != nil {
		return nil, nil, err
	}
	return measured, described, nil
}

func closeRows(rows *sql.Rows) error {
	if err := rows.Close(); err != nil {
		return fmt.Errorf("failed to close a query of the record: %w", err)
	}
	return nil
}

// pruneRecord drops history beyond its bound. It also runs at every start,
// because somebody who never runs an analysis ends no run.
func (s *SQLiteStore) pruneRecord() error {
	if err := s.inTransaction(trace.Prune); err != nil {
		return fmt.Errorf("failed to drop old history: %w", err)
	}
	return nil
}

// ClearRecord deletes the record of who did what and notes that by did so. What
// stays is decided by trace.Clear.
func (s *SQLiteStore) ClearRecord(by trace.By) error {
	if err := s.record(by, func(tx *sql.Tx) error { return trace.Clear(tx, by) }); err != nil {
		return fmt.Errorf("failed to clear the record of AI: %w", err)
	}
	return nil
}
