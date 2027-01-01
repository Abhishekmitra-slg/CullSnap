package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"strings"
)

// MarkMakers returns who gave the marks that the photos in dirPath and below
// have now: the person, an assistant or a connected program, each at most once
// for a photo. It goes by the marks themselves, not by the record's history, so
// it still holds after the history is pruned. A mark taken from a file or made
// before the record has none of the three, so it is never shown as the person's.
func (s *SQLiteStore) MarkMakers(dirPath string) (makers map[string][]trace.Kind, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Not LIKE, which treats _ as a wildcard and ignores case.
	prefix := strings.TrimSuffix(dirLikePattern(dirPath), "%")
	rows, err := s.db.Query(`SELECT DISTINCT m.path, s.kind FROM (
			SELECT path, source_id FROM selections
			UNION ALL SELECT path, source_id FROM rejected
			UNION ALL SELECT path, source_id FROM ratings WHERE rating > 0
		) m JOIN ai_sources s ON s.id = m.source_id
		WHERE substr(m.path, 1, length(?1)) = ?1 AND s.kind IN (?2, ?3, ?4)
		ORDER BY m.path, s.kind`,
		prefix, string(trace.KindPerson), string(trace.KindAssistant), string(trace.KindConnection))
	if err != nil {
		return nil, fmt.Errorf("failed to read who marked the photos: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	makers = map[string][]trace.Kind{}
	for rows.Next() {
		var path string
		var kind trace.Kind
		if err := rows.Scan(&path, &kind); err != nil {
			return nil, fmt.Errorf("failed to read who marked a photo: %w", err)
		}
		makers[path] = append(makers[path], kind)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read who marked the photos: %w", err)
	}
	logger.Log.Debug("storage: read who marked", "photos", len(makers))
	return makers, nil
}
