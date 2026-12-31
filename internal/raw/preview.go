package raw

import (
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ExtractPreview returns a screen-sized JPEG preview of the given RAW file, for
// thumbnails, duplicate detection and analysis, which have no use for more pixels
// and would pay for them in time and memory. See ExtractFullPreview.
func ExtractPreview(path string) ([]byte, error) {
	return extractPreview(path, false, nil)
}

// ExtractFullPreview returns the largest JPEG the camera stored, for looking at a
// photo up close. It differs from ExtractPreview only for CR3.
func ExtractFullPreview(path string) ([]byte, error) {
	return extractPreview(path, true, nil)
}

// extractPreview extracts an embedded JPEG with the built-in readers: the TIFF parser for CR2/NEF/ARW/DNG/ORF/RW2/PEF/NRW/SRW,
// the BMFF parser for CR3 and the RAF header parser for RAF. No external program
// is involved, so opening an untrusted photo never starts another process.
//
// Returns the JPEG bytes or an error if no preview could be extracted.
func extractPreview(path string, full bool, watch *readWatch) (data []byte, err error) {
	// Files are untrusted and callers run in goroutines, where a panic ends the app.
	defer func() {
		if r := recover(); r != nil {
			data, err = nil, fmt.Errorf("preview: reading %s panicked: %v", filepath.Base(path), r)
		}
	}()

	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return nil, errors.New("preview: file has no extension")
	}
	if !IsRAWExt(ext) {
		return nil, fmt.Errorf("preview: unsupported extension %q", ext)
	}

	logger.Log.Debug("preview: extracting", "path", path, "format", FormatName(ext))

	switch ext {
	case ".cr3":
		data, err = extractCR3Preview(path, full, watch)
	case ".raf":
		data, err = extractRAFPreview(path, watch)
	default:
		// Standard TIFF and TIFF-variant formats.
		// ORF (Olympus): TIFF with magic 0x4F52 or 0x5253 instead of 42.
		// RW2 (Panasonic): TIFF with magic 0x0055 instead of 42.
		// PEF (Pentax), NRW (Nikon), SRW (Samsung): standard TIFF (magic=42).
		data, err = extractTIFFPreview(path, watch)
	}
	if err != nil {
		logger.Log.Debug("preview: extraction failed", "path", path, "error", err)
		return nil, fmt.Errorf("preview: no preview in %s file: %w", FormatName(ext), err)
	}

	logger.Log.Debug("preview: extracted", "path", path, "size", len(data))
	return orient(path, ext, data, watch), nil
}
