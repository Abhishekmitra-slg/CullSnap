package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"strings"
)

// MarkMaker says which marks a photo has now and who gave them. A kind is empty
// where the mark is not there, or was taken from a file or made before the
// record, so that such a mark is never shown as the person's.
type MarkMaker struct {
	Flag    Flag // FlagPick or FlagReject where FlagBy is set
	FlagBy  trace.Kind
	Stars   int // above 0 where StarsBy is set
	StarsBy trace.Kind
}

// MarkMakers returns who gave the marks that the photos in dirPath and below
// have now: the person, an assistant or a connected program. It goes by the
// marks themselves, not by the record's history, so it still holds after the
// history is pruned. The marks are told apart, because a RAW and JPEG shown as
// one photo do not show every mark of both files.
func (s *SQLiteStore) MarkMakers(dirPath string) (makers map[string]MarkMaker, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Not LIKE, which treats _ as a wildcard and ignores case.
	prefix := strings.TrimSuffix(dirLikePattern(dirPath), "%")
	// A file that is picked and rejected counts as picked, as in
	// GetRejectedInDirectory.
	rows, err := s.db.Query(`SELECT m.path, m.flag, m.stars, s.kind FROM (
			SELECT path, ?2 AS flag, 0 AS stars, source_id FROM selections
			UNION ALL SELECT path, ?3, 0, source_id FROM rejected
				WHERE path NOT IN (SELECT path FROM selections WHERE path IS NOT NULL)
			UNION ALL SELECT path, '', rating, source_id FROM ratings WHERE rating > 0
		) m JOIN ai_sources s ON s.id = m.source_id
		WHERE substr(m.path, 1, length(?1)) = ?1 AND s.kind IN (?4, ?5, ?6)`,
		prefix, string(FlagPick), string(FlagReject),
		string(trace.KindPerson), string(trace.KindAssistant), string(trace.KindConnection))
	if err != nil {
		return nil, fmt.Errorf("failed to read who marked the photos: %w", err)
	}
	defer func() { err = errors.Join(err, closeRows(rows)) }()
	makers = map[string]MarkMaker{}
	for rows.Next() {
		var path string
		var flag Flag
		var stars int
		var kind trace.Kind
		if err := rows.Scan(&path, &flag, &stars, &kind); err != nil {
			return nil, fmt.Errorf("failed to read who marked a photo: %w", err)
		}
		maker := makers[path]
		if flag != "" {
			maker.Flag, maker.FlagBy = flag, kind
		} else {
			maker.Stars, maker.StarsBy = stars, kind
		}
		makers[path] = maker
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read who marked the photos: %w", err)
	}
	logger.Log.Debug("storage: read who marked", "photos", len(makers))
	return makers, nil
}
