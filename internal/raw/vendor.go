package raw

import (
	"bytes"
	"cullsnap/internal/logger"
	"encoding/binary"
	"io"
	"math"
)

// Some camera makers keep the preview in private tags that a plain TIFF walk
// never reaches. The layouts follow ExifTool's PanasonicRaw.pm, MakerNotes.pm
// and Olympus.pm.
const (
	tagPanasonicJpgFromRaw  = 0x002E // the value is the JPEG itself
	tagPanasonicJpgFromRaw2 = 0x0127 // same, on newer bodies

	tagExifIFD               = 0x8769
	tagMakerNote             = 0x927C
	tagOlympusCameraSettings = 0x2020
	tagOlympusPreviewStart   = 0x0101
	tagOlympusPreviewLength  = 0x0102
)

// vendorPreviews returns the previews that only maker-specific tags point to.
// A damaged or unknown structure yields none, so the standard previews still apply.
func vendorPreviews(r io.ReaderAt, bo binary.ByteOrder, magic uint16, ifd0Offset uint32, fileSize int64) []jpegPreview {
	switch magic {
	case rw2Magic:
		return panasonicPreviews(r, bo, int64(ifd0Offset), fileSize)
	case orfMagicOR, orfMagicRS:
		return olympusPreviews(r, bo, int64(ifd0Offset), fileSize)
	default:
		return nil
	}
}

func panasonicPreviews(r io.ReaderAt, bo binary.ByteOrder, ifd0, fileSize int64) []jpegPreview {
	entries := lookupIFD(r, bo, ifd0, fileSize, tagPanasonicJpgFromRaw, tagPanasonicJpgFromRaw2)

	var previews []jpegPreview
	for tag, e := range entries {
		if int64(e.value)+int64(e.count) > fileSize {
			continue
		}
		logger.Log.Debug("tiff: found Panasonic preview", "tag", tag, "offset", e.value, "size", e.count)
		previews = append(previews, jpegPreview{offset: e.value, size: e.count})
	}
	return previews
}

// olympusPreviews follows IFD0 → Exif IFD → MakerNote → CameraSettings.
func olympusPreviews(r io.ReaderAt, bo binary.ByteOrder, ifd0, fileSize int64) []jpegPreview {
	exif, ok := lookupIFD(r, bo, ifd0, fileSize, tagExifIFD)[tagExifIFD]
	if !ok {
		return nil
	}
	note, ok := lookupIFD(r, bo, int64(exif.value), fileSize, tagMakerNote)[tagMakerNote]
	if !ok {
		return nil
	}

	// The header decides where the IFD starts, its byte order, and what the
	// offsets inside it are relative to.
	var header [16]byte
	if _, err := r.ReadAt(header[:], int64(note.value)); err != nil {
		logger.Log.Debug("tiff: cannot read Olympus MakerNote", "offset", note.value, "error", err)
		return nil
	}
	base := int64(note.value)
	var ifd int64
	var orderMark []byte
	switch {
	case bytes.HasPrefix(header[:], []byte("OLYMPUS\x00")):
		ifd, orderMark = base+12, header[8:10]
	case bytes.HasPrefix(header[:], []byte("OM SYSTEM\x00")):
		ifd, orderMark = base+16, header[12:14]
	case bytes.HasPrefix(header[:], []byte("OLYMP\x00")):
		// The older layout uses offsets from the start of the file.
		base, ifd = 0, int64(note.value)+8
	default:
		logger.Log.Debug("tiff: unknown Olympus MakerNote header", "offset", note.value)
		return nil
	}
	switch string(orderMark) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	}

	settings, ok := lookupIFD(r, bo, ifd, fileSize, tagOlympusCameraSettings)[tagOlympusCameraSettings]
	if !ok {
		return nil
	}
	entries := lookupIFD(r, bo, base+int64(settings.value), fileSize, tagOlympusPreviewStart, tagOlympusPreviewLength)
	start, hasStart := entries[tagOlympusPreviewStart]
	length, hasLength := entries[tagOlympusPreviewLength]
	if !hasStart || !hasLength {
		return nil
	}

	offset := base + int64(start.value)
	if offset > math.MaxUint32 || offset+int64(length.value) > fileSize {
		return nil
	}
	logger.Log.Debug("tiff: found Olympus preview", "offset", offset, "size", length.value)
	return []jpegPreview{{offset: uint32(offset), size: length.value}}
}
