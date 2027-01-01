package storage

import (
	"cullsnap/internal/trace"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UnknownRating is the Rating of a sidecar that CullSnap has never agreed with.
const UnknownRating = -1

// The problems of a rating that is not the same in CullSnap and in its file.
const (
	SidecarConflict = "conflict" // both say something else; the person decides
	SidecarUnsaved  = "unsaved"  // an older rating that no file holds yet
	SidecarFailed   = "failed"   // the file could not be read or written
)

// RatingSidecar is what the .xmp file of a photo said when CullSnap last saw it.
type RatingSidecar struct {
	PhotoPath   string
	SidecarPath string
	Rating      int // the stars CullSnap and the file last agreed on, or UnknownRating
	Size        int64
	Modified    int64 // nanoseconds; 0 means that the file has to be read again
	Problem     string
}

const ratingSidecarColumns = `photo_path, sidecar_path, rating, file_size, file_modified, problem`

// GetRatingSidecar returns what is remembered about the file of a photo.
func (s *SQLiteStore) GetRatingSidecar(photo string) (RatingSidecar, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var r RatingSidecar
	err := s.db.QueryRow(`SELECT `+ratingSidecarColumns+` FROM rating_sidecars WHERE photo_path = ?`, photo).
		Scan(&r.PhotoPath, &r.SidecarPath, &r.Rating, &r.Size, &r.Modified, &r.Problem)
	if errors.Is(err, sql.ErrNoRows) {
		return RatingSidecar{}, false, nil
	}
	if err != nil {
		return RatingSidecar{}, false, fmt.Errorf("failed to read the rating file of %s: %w", photo, err)
	}
	return r, true, nil
}

// SaveRatingSidecar remembers what the file of a photo says.
func (s *SQLiteStore) SaveRatingSidecar(r RatingSidecar) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT OR REPLACE INTO rating_sidecars (`+ratingSidecarColumns+`) VALUES (?, ?, ?, ?, ?, ?)`,
		r.PhotoPath, r.SidecarPath, r.Rating, r.Size, r.Modified, r.Problem)
	if err != nil {
		return fmt.Errorf("failed to remember the rating file of %s: %w", r.PhotoPath, err)
	}
	return nil
}

// DeleteRatingSidecar forgets the file of a photo.
func (s *SQLiteStore) DeleteRatingSidecar(photo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM rating_sidecars WHERE photo_path = ?`, photo); err != nil {
		return fmt.Errorf("failed to forget the rating file of %s: %w", photo, err)
	}
	return nil
}

// forgetRatingFiles drops what is remembered about the files of photos whose
// stars change place or are cleared. It is dropped, not moved along: what was
// agreed for one path, kept beside other stars, would pass for a change made in
// CullSnap and be written over the file that has the name now. Without it the two
// are compared afresh, which never replaces stars that a file holds.
func forgetRatingFiles(tx *sql.Tx, photos ...string) error {
	for _, photo := range photos {
		if _, err := tx.Exec(`DELETE FROM rating_sidecars WHERE photo_path = ?`, photo); err != nil {
			return fmt.Errorf("failed to forget the rating file of %s: %w", photo, err)
		}
	}
	return nil
}

// GetRatingSidecarsInDirectory returns what is remembered below dirPath, sorted
// by photo.
func (s *SQLiteStore) GetRatingSidecarsInDirectory(dirPath string) (found []RatingSidecar, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Not LIKE, which treats _ as a wildcard: these rows decide what gets written.
	prefix := strings.TrimSuffix(dirLikePattern(dirPath), "%")
	rows, err := s.db.Query(`SELECT `+ratingSidecarColumns+` FROM rating_sidecars
		WHERE substr(photo_path, 1, length(?1)) = ?1 ORDER BY photo_path`, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to query rating files: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close rating files query: %w", closeErr)
		}
	}()
	for rows.Next() {
		var r RatingSidecar
		if err := rows.Scan(&r.PhotoPath, &r.SidecarPath, &r.Rating, &r.Size, &r.Modified, &r.Problem); err != nil {
			return nil, fmt.Errorf("failed to read a rating file: %w", err)
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read rating files: %w", err)
	}
	return found, nil
}

// GetRating returns the stars of a photo, 0 for none.
func (s *SQLiteStore) GetRating(path string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var rating int
	err := s.db.QueryRow(`SELECT rating FROM ratings WHERE path = ?`, path).Scan(&rating)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("failed to read the rating of %s: %w", path, err)
	}
	return rating, nil
}

// TakeRating gives a photo the stars of its file, but only while it still has the
// stars that were compared with the file: a key pressed meanwhile wins. It says
// whether it did.
func (s *SQLiteStore) TakeRating(path string, compared, stars int) (bool, error) {
	taken := false
	err := s.inTransaction(func(tx *sql.Tx) error {
		now, maker, err := currentRating(tx, path)
		if err != nil || now != compared {
			return err
		}
		stars = max(stars, 0)
		if stars != now {
			// Whoever set them did so in another program.
			by, err := trace.File(tx)
			if err != nil {
				return err
			}
			if _, err := trace.Record(tx, by, starsEntry(path, now, stars, maker.source)); err != nil {
				return err
			}
			maker = markMaker{source: by.Source()}
		}
		err = writeRating(tx, path, stars, maker, time.Now().UTC())
		taken = err == nil
		return err
	})
	if err != nil {
		return false, fmt.Errorf("failed to take the rating of %s: %w", path, err)
	}
	return taken, nil
}
