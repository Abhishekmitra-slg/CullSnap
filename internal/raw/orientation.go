package raw

import (
	"bytes"
	"cullsnap/internal/logger"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The camera records how it was held in the RAW file, but most embedded previews
// carry no Exif block of their own and would be shown sideways. Copying the tag
// into the preview lets every viewer and decoder turn it, without re-encoding.

const tagOrientation = 0x0112

// cr3MetadataUUID marks the box of a CR3 file that holds its Exif directories.
var cr3MetadataUUID = [16]byte{
	0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0,
	0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48,
}

// orient returns the preview marked with the orientation of the RAW file at path.
// A preview with its own Exif block is left as the camera wrote it.
func orient(path, ext string, preview []byte, watch *readWatch) []byte {
	if ext == ".raf" || len(preview) < 2 || hasExif(preview) {
		return preview // a RAF preview is a complete Exif JPEG
	}
	value := readOrientation(path, ext, watch)
	if value < 2 || value > 8 {
		return preview
	}
	// Values 5 to 8 turn the picture by a quarter. A preview that is already
	// upright must not be turned again.
	if value >= 5 && isPortrait(preview) {
		return preview
	}
	logger.Log.Debug("preview: marking orientation", "path", path, "orientation", value)

	segment := []byte{
		0xFF, 0xE1, 0x00, 34, // APP1 and its length
		'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0, // TIFF header
		1, 0, // one entry: orientation, SHORT, count 1
		0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(value), 0, 0, 0,
		0, 0, 0, 0, // no further directory
	}
	out := make([]byte, 0, len(preview)+len(segment))
	out = append(out, preview[:2]...)
	out = append(out, segment...)
	return append(out, preview[2:]...)
}

// IsTurned reports whether the RAW file at path records that its picture has to be
// turned or mirrored to stand upright, and its preview relies on us to say so.
func IsTurned(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if !IsRAWExt(ext) || ext == ".raf" {
		return false
	}
	value := readOrientation(path, ext, nil)
	return value >= 2 && value <= 8
}

// hasExif reports whether the JPEG has an Exif block before its picture data.
func hasExif(data []byte) bool {
	for i := 2; i+10 <= len(data) && data[i] == 0xFF; {
		marker := data[i+1]
		if marker == 0xDA { // start of scan
			break
		}
		if marker == 0xE1 && bytes.HasPrefix(data[i+4:], []byte("Exif\x00\x00")) {
			return true
		}
		i += 2 + int(binary.BigEndian.Uint16(data[i+2:]))
	}
	return false
}

// readOrientation returns the Exif orientation of a RAW file, or 0 if unknown.
func readOrientation(path, ext string, watch *readWatch) int {
	f, err := os.Open(path)
	if err != nil {
		logger.Log.Debug("preview: cannot read orientation", "path", path, "error", err)
		watch.note(err)
		return 0
	}
	defer func() { _ = f.Close() }() // read-only

	info, err := f.Stat()
	if err != nil {
		logger.Log.Debug("preview: cannot read orientation", "path", path, "error", err)
		watch.note(err)
		return 0
	}
	size := info.Size()
	src := watch.reader(f)

	if ext != ".cr3" {
		return tiffOrientation(src, 0, size)
	}
	// CMT1 is a small TIFF file of its own.
	if cmt, ok := cr3Metadata(src, size, "CMT1"); ok {
		return tiffOrientation(src, cmt.offset, cmt.size)
	}
	return 0
}

// cr3Metadata finds one of the metadata boxes of a CR3 file.
func cr3Metadata(r io.ReaderAt, size int64, name string) (sample, bool) {
	for _, moov := range childBoxes(r, 0, size, "moov") {
		for _, box := range childBoxes(r, moov.offset, moov.offset+moov.size, "uuid") {
			var uuid [16]byte
			if _, err := r.ReadAt(uuid[:], box.offset); err != nil || uuid != cr3MetadataUUID {
				continue
			}
			for _, cmt := range childBoxes(r, box.offset+16, box.offset+box.size, name) {
				return cmt, true
			}
		}
	}
	return sample{}, false
}

// CR3Exif returns the Exif directory of a CR3 file, which holds the capture time, as a
// TIFF structure. Its preview does not carry it.
func CR3Exif(path string) ([]byte, error) {
	const maxExif = 1 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect: %w", err)
	}
	watch := &readWatch{}
	src := watch.reader(f)
	cmt, ok := cr3Metadata(src, info.Size(), "CMT2")
	if watch.err != nil {
		return nil, fmt.Errorf("failed to read the boxes: %w", watch.err)
	}
	if !ok || cmt.size > maxExif {
		return nil, errors.New("no Exif directory")
	}
	data := make([]byte, cmt.size)
	if _, err := src.ReadAt(data, cmt.offset); err != nil {
		return nil, fmt.Errorf("failed to read the Exif directory: %w", err)
	}
	return data, nil
}

// tiffOrientation reads the orientation from the first directory of the TIFF
// structure that starts at base.
func tiffOrientation(r io.ReaderAt, base, size int64) int {
	section := io.NewSectionReader(r, base, size)
	var header [8]byte
	if _, err := section.ReadAt(header[:], 0); err != nil {
		return 0
	}
	var bo binary.ByteOrder = binary.LittleEndian
	switch string(header[0:2]) {
	case "II":
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	entry, ok := lookupIFD(section, bo, int64(bo.Uint32(header[4:8])), size, tagOrientation)[tagOrientation]
	if !ok {
		return 0
	}
	if bo == binary.BigEndian {
		return int(entry.value >> 16) // a SHORT fills the first half of the field
	}
	return int(entry.value & 0xFFFF)
}

// isPortrait reports whether the stored picture is taller than it is wide.
func isPortrait(data []byte) bool {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Height > cfg.Width
}
