package exif

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"runtime"
	"testing"
	"time"
)

type field struct {
	tag, typ uint16
	count    uint32
	data     []byte // stored elsewhere in the file if longer than 4 bytes
}

// buildTIFF writes the directories one after another. Each one points to the
// next, except that the second is the EXIF directory of the first if linkEXIF.
func buildTIFF(order binary.AppendByteOrder, linkEXIF bool, dirs ...[]field) []byte {
	out := []byte("II*\x00")
	if order == binary.AppendByteOrder(binary.BigEndian) {
		out = []byte("MM\x00*")
	}
	out = order.AppendUint32(out, 8)
	for i, fields := range dirs {
		size := 2 + 12*len(fields) + 4
		if linkEXIF && i == 0 {
			size += 12
		}
		end := len(out) + size
		for _, f := range fields {
			if len(f.data) > 4 {
				end += len(f.data)
			}
		}

		var extra []byte
		extraAt := len(out) + size
		n := len(fields)
		if linkEXIF && i == 0 {
			n++
		}
		out = order.AppendUint16(out, uint16(n))
		for _, f := range fields {
			out = order.AppendUint16(out, f.tag)
			out = order.AppendUint16(out, f.typ)
			out = order.AppendUint32(out, f.count)
			if len(f.data) > 4 {
				out = order.AppendUint32(out, uint32(extraAt+len(extra)))
				extra = append(extra, f.data...)
			} else {
				out = append(out, append(f.data, make([]byte, 4-len(f.data))...)...)
			}
		}
		next := uint32(end)
		if linkEXIF && i == 0 {
			out = order.AppendUint16(out, tagExifIFD)
			out = order.AppendUint16(out, typeLong)
			out = order.AppendUint32(out, 1)
			out = order.AppendUint32(out, next)
			next = 0
		}
		if i == len(dirs)-1 {
			next = 0
		}
		out = append(order.AppendUint32(out, next), extra...)
	}
	return out
}

func text(tag uint16, s string) field {
	return field{tag, typeASCII, uint32(len(s) + 1), append([]byte(s), 0)}
}

func rational(order binary.AppendByteOrder, tag uint16, num, den uint32) field {
	return field{tag, typeRational, 1, order.AppendUint32(order.AppendUint32(nil, num), den)}
}

func photo(order binary.AppendByteOrder) []byte {
	return buildTIFF(order, true,
		[]field{text(tagMake, "ACME"), text(tagModel, "X1"), text(tagDateTime, "2025:01:01 00:00:00")},
		[]field{
			rational(order, tagExposureTime, 1, 250),
			rational(order, tagFNumber, 28, 10),
			{tagISO, typeShort, 1, order.AppendUint16(nil, 400)},
			text(tagDateOriginal, "2024:06:29 15:36:01"),
			text(tagLensModel, "24-70mm"),
		})
}

func inJPEG(tiff []byte) []byte {
	segment := func(content string) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(content)+2)), content...)
	}
	out := []byte{0xFF, 0xD8}
	out = append(out, segment("http://ns.adobe.com/xap/1.0/\x00<x/>")...)
	out = append(out, segment("Exif\x00\x00"+string(tiff))...)
	return append(out, 0xFF, 0xD9)
}

func decode(data []byte) (*Data, error) {
	return Decode(bytes.NewReader(data), int64(len(data)))
}

func TestDecode(t *testing.T) {
	want := Data{
		Make: "ACME", Model: "X1", LensModel: "24-70mm", ISO: "400",
		FNumber: Rational{28, 10}, ExposureTime: Rational{1, 250},
		DateTaken: time.Date(2024, 6, 29, 15, 36, 1, 0, time.Local),
		LocalTime: "2024-06-29T15:36:01",
	}
	for name, data := range map[string][]byte{
		"little-endian TIFF":     photo(binary.LittleEndian),
		"big-endian TIFF":        photo(binary.BigEndian),
		"JPEG with XMP in front": inJPEG(photo(binary.BigEndian)),
	} {
		got, err := decode(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if *got != want {
			t.Errorf("%s: got %+v, want %+v", name, *got, want)
		}
	}
}

func TestDecode_UsesModifiedDateWithoutOriginal(t *testing.T) {
	got, err := decode(buildTIFF(binary.LittleEndian, false, []field{text(tagDateTime, "2025:01:02 03:04:05")}))
	if err != nil || !got.DateTaken.Equal(time.Date(2025, 1, 2, 3, 4, 5, 0, time.Local)) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestThumbnail(t *testing.T) {
	order := binary.LittleEndian
	build := func(offset, length uint32) []byte {
		return buildTIFF(order, false, nil, []field{
			{tagThumbOffset, typeLong, 1, order.AppendUint32(nil, offset)},
			{tagThumbLength, typeLong, 1, order.AppendUint32(nil, length)},
		})
	}
	offset := uint32(len(build(0, 0)))
	data := inJPEG(append(build(offset, 5), "thumb"...))
	got, err := Thumbnail(bytes.NewReader(data), int64(len(data)))
	if err != nil || string(got) != "thumb" {
		t.Errorf("got %q, %v", got, err)
	}

	for _, length := range []uint32{0, 6, 1<<32 - 1} {
		data := append(build(offset, length), "thumb"...)
		if got, err := Thumbnail(bytes.NewReader(data), int64(len(data))); err == nil {
			t.Errorf("length %d: got %q, want an error", length, got)
		}
	}
}

// allocated returns how many bytes f allocates in total.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestDecode_CraftedFilesUseLittleMemory(t *testing.T) {
	order := binary.LittleEndian
	repeated := make([]field, 20000)
	for i := range repeated {
		// Every entry claims the same large part of the file.
		repeated[i] = field{tagMake, typeASCII, 200000, []byte{8, 0, 0, 0}}
	}
	loop := buildTIFF(order, false, nil, nil)
	order.PutUint32(loop[len(loop)-4:], 8) // the second directory points back to the first

	for name, data := range map[string][]byte{
		// 4 x 0x40000001 is 4 in 32 bits, so the value looks like it fits.
		"count that overflows": buildTIFF(order, false, []field{{tagISO, typeLong, 0x40000001, nil}}),
		"huge text":            buildTIFF(order, false, []field{{tagMake, typeASCII, 1<<32 - 1, nil}}),
		"repeated tags":        buildTIFF(order, false, repeated),
		"directory loop":       loop,
	} {
		used := allocated(func() {
			_, _ = decode(data)
			_, _ = Thumbnail(bytes.NewReader(data), int64(len(data)))
		})
		if used > 4<<20 {
			t.Errorf("%s: %d byte file used %d bytes", name, len(data), used)
		}
	}
}

func TestDecode_DamagedFilesDoNotPanic(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, good := range [][]byte{photo(binary.LittleEndian), inJPEG(photo(binary.BigEndian))} {
		for i := 0; i < 20000; i++ {
			data := bytes.Clone(good[:len(good)-rng.Intn(len(good)/2)])
			for j := 0; j < 1+rng.Intn(4); j++ {
				data[rng.Intn(len(data))] = byte(rng.Intn(256))
			}
			_, _ = decode(data)
			_, _ = Thumbnail(bytes.NewReader(data), int64(len(data)))
		}
	}
}

func FuzzDecode(f *testing.F) {
	order := binary.LittleEndian
	f.Add(photo(order))
	f.Add(inJPEG(photo(binary.BigEndian)))
	f.Add(inJPEG(buildTIFF(order, false, nil, []field{
		{tagThumbOffset, typeLong, 1, order.AppendUint32(nil, 8)},
		{tagThumbLength, typeLong, 1, order.AppendUint32(nil, 4)},
	})))
	f.Fuzz(func(t *testing.T, data []byte) {
		if d, err := decode(data); err == nil {
			for _, s := range []string{d.Make, d.Model, d.LensModel} {
				if len(s) > maxText {
					t.Errorf("text of %d bytes", len(s))
				}
			}
		}
		if thumb, err := Thumbnail(bytes.NewReader(data), int64(len(data))); err == nil && !bytes.Contains(data, thumb) {
			t.Error("the thumbnail is not part of the file")
		}
	})
}

func TestLocalTime(t *testing.T) {
	tests := []struct{ date, fraction, want string }{
		{"2026:05:01 14:03:09", "", "2026-05-01T14:03:09"},
		{"2026:05:01 14:03:09", "07", "2026-05-01T14:03:09.07"},
		{"2026:05:01 14:03:09", "25   ", "2026-05-01T14:03:09.25"},
		{"2026:05:01 14:03:09", "2x", "2026-05-01T14:03:09"},
		{"2026:05:01 14:03:09", "1234567890", "2026-05-01T14:03:09"},
		// An hour that a change to summer time skips in some zones is kept as it is.
		{"2026:03:08 02:30:00", "", "2026-03-08T02:30:00"},
		{"0000:00:00 00:00:00", "5", ""},
		{"2026:02:30 10:00:00", "", ""},
		{"", "5", ""},
	}
	for _, tt := range tests {
		if got := localTime(tt.date, tt.fraction); got != tt.want {
			t.Errorf("localTime(%q, %q) = %q, want %q", tt.date, tt.fraction, got, tt.want)
		}
	}
}

func TestDecode_FractionAndOrientation(t *testing.T) {
	order := binary.LittleEndian
	orientation := func(value uint16) field {
		return field{tag: tagOrientation, typ: typeShort, count: 1, data: order.AppendUint16(nil, value)}
	}
	original := []field{text(tagDateOriginal, "2025:01:02 03:04:05"), text(tagSubSecOrig, "48")}
	got, err := decode(buildTIFF(order, true, []field{orientation(6)}, original))
	if err != nil || got.LocalTime != "2025-01-02T03:04:05.48" || got.Orientation != 6 {
		t.Errorf("got %+v, %v", got, err)
	}

	// The fraction of another date is not used, and 9 is no orientation.
	got, err = decode(buildTIFF(order, true,
		[]field{orientation(9), text(tagDateTime, "2025:01:02 03:04:05")}, []field{text(tagSubSecOrig, "48")}))
	if err != nil || got.LocalTime != "2025-01-02T03:04:05" || got.Orientation != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}
