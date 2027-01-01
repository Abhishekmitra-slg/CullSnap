package storage

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// PhotoInfo is what was read from a photo file. FileSize and FileModified name the
// content it was read from, so that a replaced file is read again.
type PhotoInfo struct {
	Path         string
	FileSize     int64
	FileModified int64 // nanoseconds since 1970
	TakenAt      string
	Width        int
	Height       int
	Orientation  int
}

// Describes reports whether p was read from a file of this size and date, and so
// still says what that file holds.
func (p PhotoInfo) Describes(size int64, modified time.Time) bool {
	return p.FileSize == size && p.FileModified == modified.UnixNano()
}

// PhotoInfosBelow returns what is stored about the files in dir and its folders, by
// path. It does not check whether the files are still the same.
func (s *SQLiteStore) PhotoInfosBelow(dir string) (infos map[string]PhotoInfo, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Not LIKE, which treats _ as a wildcard and ignores case.
	// A drive or the root folder already ends in a separator.
	prefix := filepath.Clean(dir)
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	rows, err := s.db.Query(`SELECT photo_path, file_size, file_modified, taken_at, width, height, orientation
		FROM photo_info WHERE substr(photo_path, 1, length(?1)) = ?1`, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to read photo information: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to read photo information: %w", closeErr)
		}
	}()

	infos = map[string]PhotoInfo{}
	for rows.Next() {
		var i PhotoInfo
		if err := rows.Scan(&i.Path, &i.FileSize, &i.FileModified, &i.TakenAt, &i.Width, &i.Height, &i.Orientation); err != nil {
			return nil, fmt.Errorf("failed to read photo information: %w", err)
		}
		infos[i.Path] = i
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read photo information: %w", err)
	}
	return infos, nil
}

// SavePhotoInfos stores what was read from several files in one transaction.
func (s *SQLiteStore) SavePhotoInfos(infos []PhotoInfo) error {
	if len(infos) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to save photo information: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // does nothing once committed

	for _, i := range infos {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO photo_info
			(photo_path, file_size, file_modified, taken_at, width, height, orientation)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			i.Path, i.FileSize, i.FileModified, i.TakenAt, i.Width, i.Height, i.Orientation); err != nil {
			return fmt.Errorf("failed to save photo information: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save photo information: %w", err)
	}
	return nil
}
