package dedupe

import (
	"bytes"
	"context"
	"cullsnap/internal/exif"
	"cullsnap/internal/heic"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// PhotoMeta holds enriched information about a photo, specifically EXIF data.
type PhotoMeta struct {
	Group      *DuplicateGroup
	DateTaken  time.Time
	HasDate    bool
	CameraMake string
}

// isTIFFBasedRAW returns true for RAW formats whose file structure starts with
// a TIFF header, meaning exif.Decode can read EXIF directly from the file.
func isTIFFBasedRAW(ext string) bool {
	switch ext {
	case ".cr2", ".nef", ".arw", ".dng":
		return true
	}
	return false
}

// readEXIF reads the EXIF data of a photo. Only a HEIC file is loaded whole, up to
// the size limit of the heic package.
func readEXIF(path string) (*exif.Data, error) {
	ext := strings.ToLower(filepath.Ext(path))

	// HEIC keeps its EXIF data as an item of the container, not where exif.Decode looks.
	// What is not a container, such as a JPEG under a HEIC name, is read like any photo.
	if raw.IsHEICExt(ext) {
		if _, _, tiff, err := heic.Metadata(path); err == nil {
			return exif.Decode(bytes.NewReader(tiff), int64(len(tiff)))
		}
	}

	// Non-TIFF RAW formats: extract EXIF from the embedded JPEG preview.
	if raw.IsRAWExt(ext) && !isTIFFBasedRAW(ext) {
		preview, err := raw.ExtractPreview(path)
		if err != nil {
			return nil, fmt.Errorf("RAW preview extraction failed: %w", err)
		}
		return exif.Decode(bytes.NewReader(preview), int64(len(preview)))
	}

	// TIFF-based RAW and JPEG: exif.Decode works directly on the file.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() // read-only
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return exif.Decode(file, info.Size())
}

// ExtractDateTaken returns the date a photo was taken, or false if it is unknown.
func ExtractDateTaken(path string) (time.Time, bool) {
	e, err := readEXIF(path)
	if err != nil || e.DateTaken.IsZero() {
		return time.Time{}, false
	}
	return e.DateTaken, true
}

// FullEXIF contains detailed EXIF metadata for display purposes.
type FullEXIF struct {
	Camera    string
	Lens      string
	ISO       string
	Aperture  string
	Shutter   string
	DateTaken string
}

// shutterSpeed writes an exposure time as cameras show it, or returns "" without one.
// Short times are fractions whatever the file stores: many cameras write 1/200 s as
// 10/2000, which one decimal would turn into "0.0s".
func shutterSpeed(t exif.Rational) string {
	if t.Den == 0 {
		return ""
	}
	seconds := float64(t.Num) / float64(t.Den)
	switch {
	case seconds <= 0:
		return ""
	case t.Num == 1 && t.Den > 1:
		return fmt.Sprintf("1/%ds", t.Den)
	case seconds < 0.3: // from 0.3 s on cameras show decimals
		return fmt.Sprintf("1/%.0fs", 1/seconds)
	default:
		return fmt.Sprintf("%.1fs", seconds)
	}
}

// ExtractFullEXIF extracts comprehensive EXIF metadata from a photo.
func ExtractFullEXIF(path string) (*FullEXIF, error) {
	e, err := readEXIF(path)
	if err != nil {
		return nil, err
	}

	info := &FullEXIF{
		Camera: strings.TrimSpace(e.Make + " " + e.Model),
		Lens:   e.LensModel,
		ISO:    e.ISO,
	}
	if f := e.FNumber; f.Den != 0 {
		info.Aperture = fmt.Sprintf("f/%.1f", float64(f.Num)/float64(f.Den))
	}
	info.Shutter = shutterSpeed(e.ExposureTime)
	if !e.DateTaken.IsZero() {
		info.DateTaken = e.DateTaken.Format("Jan 2, 2006 3:04 PM")
	}
	// An Exif block can hold none of these, such as the one that only turns a RAW
	// preview. There is then nothing to show.
	if *info == (FullEXIF{}) {
		logger.Log.Debug("exif: no fields to show", "path", path)
		return nil, fmt.Errorf("no EXIF details in %s", filepath.Base(path))
	}
	return info, nil
}

// SortGroupsByDate extracts dates from the "Unique" representation inside a group
// and sorts the groups chronologically. When dateCache is non-nil, cached dates
// are used instead of re-reading files from disk.
func SortGroupsByDate(ctx context.Context, groups []*DuplicateGroup, dateCache map[string]time.Time) error {
	// 1. Assign Date Taken to each group based on the representative unique photo
	type GroupMeta struct {
		G     *DuplicateGroup
		Date  time.Time
		Valid bool
	}

	metaList := make([]*GroupMeta, len(groups))

	for i, g := range groups {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		var representative string
		if len(g.Photos) > 0 {
			representative = g.Photos[0].Path // Fallback
			for _, p := range g.Photos {
				if p.IsUnique {
					representative = p.Path
					break
				}
			}
		}

		if representative != "" {
			if date, ok := dateCache[representative]; ok {
				metaList[i] = &GroupMeta{G: g, Date: date, Valid: true}
			} else {
				date, valid := ExtractDateTaken(representative)
				metaList[i] = &GroupMeta{G: g, Date: date, Valid: valid}
			}
		} else {
			metaList[i] = &GroupMeta{G: g, Valid: false}
		}
	}

	// 2. Sort the groups: Valid dates first (ascending), then invalid dates
	sort.Slice(metaList, func(i, j int) bool {
		m1 := metaList[i]
		m2 := metaList[j]

		if m1.Valid && m2.Valid {
			return m1.Date.Before(m2.Date)
		}
		if m1.Valid && !m2.Valid {
			return true // Put valid dates before invalid ones
		}
		if !m1.Valid && m2.Valid {
			return false
		}
		// If both invalid, sort by path string just to keep consistent order
		if len(m1.G.Photos) > 0 && len(m2.G.Photos) > 0 {
			return m1.G.Photos[0].Path < m2.G.Photos[0].Path
		}
		return false
	})

	// 3. Reconstruct into the original slice inline
	for i, m := range metaList {
		groups[i] = m.G
	}
	return nil
}
