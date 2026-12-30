// Package exif reads the few EXIF fields CullSnap uses. It reads at most three
// directories and a limited amount of each value, so a damaged or crafted file
// cannot make it loop or use up memory.
package exif

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// Limits on what is read from a file.
const (
	maxSegments  = 1000 // JPEG segments searched for EXIF data
	maxText      = 1024
	maxThumbnail = 32 << 20
)

const (
	tagMake         = 0x010F
	tagModel        = 0x0110
	tagDateTime     = 0x0132
	tagOrientation  = 0x0112
	tagThumbOffset  = 0x0201
	tagThumbLength  = 0x0202
	tagExposureTime = 0x829A
	tagFNumber      = 0x829D
	tagExifIFD      = 0x8769
	tagISO          = 0x8827
	tagDateOriginal = 0x9003
	tagSubSecOrig   = 0x9291
	tagLensModel    = 0xA434
)

const (
	typeASCII     = 2
	typeShort     = 3
	typeLong      = 4
	typeRational  = 5
	typeSRational = 10
)

var errNoEXIF = errors.New("exif: no EXIF data")

// Rational is a fraction. Den is 0 if the photo does not have the value.
type Rational struct {
	Num, Den int64
}

// Data holds the EXIF fields of a photo. Missing fields are zero.
type Data struct {
	Make, Model, LensModel, ISO string
	FNumber, ExposureTime       Rational
	DateTaken                   time.Time
	// LocalTime is DateTaken as the camera wrote it, such as "2026-05-01T14:03:09", or
	// with a fraction of a second, which tells the photos of a burst apart. Unlike
	// DateTaken it names no time zone, so it cannot shift.
	LocalTime string
	// Orientation says how the picture is stored, from 1 to 8, or 0 if unknown.
	Orientation int
}

// Decode reads the EXIF data of a JPEG or TIFF-based file of the given size.
func Decode(r io.ReaderAt, size int64) (*Data, error) {
	t, ifd0, err := open(r, size)
	if err != nil {
		return nil, err
	}

	d := &Data{}
	var exifIFD uint32
	var original, modified, fraction string
	// A crafted file can repeat a tag 65535 times, so each text is read once per directory.
	var seen map[uint16]bool
	text := func(to *string, e entry) {
		if !seen[e.tag] {
			seen[e.tag] = true
			*to = t.text(e)
		}
	}
	read := func(e entry) {
		switch e.tag {
		case tagMake:
			text(&d.Make, e)
		case tagModel:
			text(&d.Model, e)
		case tagLensModel:
			text(&d.LensModel, e)
		case tagISO:
			if v, ok := t.integer(e); ok {
				d.ISO = strconv.FormatUint(uint64(v), 10)
			}
		case tagFNumber:
			d.FNumber = t.rational(e)
		case tagExposureTime:
			d.ExposureTime = t.rational(e)
		case tagDateOriginal:
			text(&original, e)
		case tagDateTime:
			text(&modified, e)
		case tagSubSecOrig:
			text(&fraction, e)
		case tagOrientation:
			if v, ok := t.integer(e); ok && v >= 1 && v <= 8 && d.Orientation == 0 {
				d.Orientation = int(v)
			}
		case tagExifIFD:
			exifIFD, _ = t.integer(e)
		}
	}

	seen = map[uint16]bool{}
	if _, err := t.directory(ifd0, read); err != nil {
		return nil, err
	}
	if exifIFD != 0 {
		seen = map[uint16]bool{}
		// The main directory is still useful if this one is damaged.
		_, _ = t.directory(exifIFD, read)
	}

	if original == "" {
		// The fraction belongs to the original date only.
		original, fraction = modified, ""
	}
	if date, err := time.ParseInLocation("2006:01:02 15:04:05", original, time.Local); err == nil {
		d.DateTaken = date
	}
	d.LocalTime = localTime(original, fraction)
	return d, nil
}

// localTime writes an EXIF date so that dates sort as text, or returns "" for a date
// that does not exist.
func localTime(date, fraction string) string {
	// UTC has no hours that are skipped or repeated, so the text is kept as it is.
	parsed, err := time.Parse("2006:01:02 15:04:05", date)
	if err != nil || parsed.Year() < 1 {
		return ""
	}
	text := parsed.Format("2006-01-02T15:04:05")
	fraction = strings.TrimSpace(fraction)
	if len(fraction) > 9 || strings.Trim(fraction, "0123456789") != "" {
		return text
	}
	if fraction != "" {
		text += "." + fraction
	}
	return text
}

// Thumbnail returns the JPEG thumbnail stored in the EXIF data.
func Thumbnail(r io.ReaderAt, size int64) ([]byte, error) {
	t, ifd0, err := open(r, size)
	if err != nil {
		return nil, err
	}
	ifd1, err := t.directory(ifd0, func(entry) {})
	if err != nil {
		return nil, err
	}

	var offset, length uint32
	if ifd1 != 0 {
		_, err = t.directory(ifd1, func(e entry) {
			switch e.tag {
			case tagThumbOffset:
				offset, _ = t.integer(e)
			case tagThumbLength:
				length, _ = t.integer(e)
			}
		})
	}
	if err != nil {
		return nil, err
	}
	if length == 0 || length > maxThumbnail || int64(offset)+int64(length) > t.r.Size() {
		return nil, errors.New("exif: no usable thumbnail")
	}
	data := make([]byte, length)
	if _, err := t.r.ReadAt(data, int64(offset)); err != nil {
		return nil, err
	}
	return data, nil
}

// tiff reads the TIFF structure that holds EXIF data. Offsets are relative to r.
type tiff struct {
	r     *io.SectionReader
	order binary.ByteOrder
}

type entry struct {
	tag, typ uint16
	count    uint32
	value    []byte // 4 bytes: the value, or its offset if it does not fit
}

// open finds the TIFF structure and the offset of its first directory.
func open(r io.ReaderAt, size int64) (*tiff, uint32, error) {
	section := io.NewSectionReader(r, 0, size)
	var header [8]byte
	if _, err := section.ReadAt(header[:], 0); err != nil {
		return nil, 0, errNoEXIF
	}
	if header[0] == 0xFF && header[1] == 0xD8 {
		var err error
		if section, err = findInJPEG(section); err != nil {
			return nil, 0, err
		}
		if _, err := section.ReadAt(header[:], 0); err != nil {
			return nil, 0, errNoEXIF
		}
	}

	t := &tiff{r: section}
	switch string(header[:4]) {
	case "II*\x00":
		t.order = binary.LittleEndian
	case "MM\x00*":
		t.order = binary.BigEndian
	default:
		return nil, 0, errNoEXIF
	}
	return t, t.order.Uint32(header[4:]), nil
}

// findInJPEG returns the TIFF structure inside the EXIF segment of a JPEG.
func findInJPEG(r *io.SectionReader) (*io.SectionReader, error) {
	pos := int64(2)
	for i := 0; i < maxSegments; i++ {
		var b [10]byte
		if n, _ := r.ReadAt(b[:], pos); n < 4 || b[0] != 0xFF {
			return nil, errNoEXIF
		}
		marker := b[1]
		switch {
		case marker == 0xFF: // padding
			pos++
			continue
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // no content
			pos += 2
			continue
		case marker == 0xDA || marker == 0xD9: // image data, end of image
			return nil, errNoEXIF
		}
		length := int64(binary.BigEndian.Uint16(b[2:4]))
		if length < 2 {
			return nil, errNoEXIF
		}
		if marker == 0xE1 && length >= 8 && string(b[4:10]) == "Exif\x00\x00" {
			return io.NewSectionReader(r, pos+10, min(length-8, r.Size()-pos-10)), nil
		}
		pos += 2 + length
	}
	return nil, errNoEXIF
}

// directory calls visit for every entry and returns the next directory's offset.
func (t *tiff) directory(offset uint32, visit func(entry)) (uint32, error) {
	var count [2]byte
	if _, err := t.r.ReadAt(count[:], int64(offset)); err != nil {
		return 0, errors.New("exif: directory is outside the file")
	}
	// At most 65535 entries, so under 800 KB.
	size := int(t.order.Uint16(count[:])) * 12
	buf := make([]byte, size+4)
	n, _ := t.r.ReadAt(buf, int64(offset)+2)
	if n < size {
		return 0, errors.New("exif: directory is cut off")
	}
	for b := buf[:size]; len(b) > 0; b = b[12:] {
		visit(entry{
			tag:   t.order.Uint16(b),
			typ:   t.order.Uint16(b[2:]),
			count: t.order.Uint32(b[4:]),
			value: b[8:12],
		})
	}
	if n < len(buf) {
		return 0, nil
	}
	return t.order.Uint32(buf[size:]), nil
}

func (t *tiff) text(e entry) string {
	if e.typ != typeASCII {
		return ""
	}
	b := e.value[:min(e.count, 4)]
	if e.count > 4 {
		b = make([]byte, min(e.count, maxText))
		n, _ := t.r.ReadAt(b, int64(t.order.Uint32(e.value)))
		b = b[:n]
	}
	b, _, _ = bytes.Cut(b, []byte{0})
	return strings.TrimSpace(string(b))
}

// integer returns the first value of a SHORT or LONG entry.
func (t *tiff) integer(e entry) (uint32, bool) {
	switch {
	case e.typ == typeShort && (e.count == 1 || e.count == 2):
		return uint32(t.order.Uint16(e.value)), true
	case e.typ == typeLong && e.count == 1:
		return t.order.Uint32(e.value), true
	}
	return 0, false
}

func (t *tiff) rational(e entry) Rational {
	var b [8]byte
	if (e.typ != typeRational && e.typ != typeSRational) || e.count == 0 {
		return Rational{}
	}
	if _, err := t.r.ReadAt(b[:], int64(t.order.Uint32(e.value))); err != nil {
		return Rational{}
	}
	num, den := t.order.Uint32(b[:]), t.order.Uint32(b[4:])
	if e.typ == typeSRational {
		return Rational{int64(int32(num)), int64(int32(den))}
	}
	return Rational{int64(num), int64(den)}
}
