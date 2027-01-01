package photoinfo

import (
	"bytes"
	"cullsnap/internal/logger"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// entry is one EXIF entry with its value.
type entry struct {
	tag, typ uint16
	value    []byte
	count    uint32
}

func short(tag, v uint16) entry {
	return entry{tag, 3, binary.LittleEndian.AppendUint16(nil, v), 1}
}

func ascii(tag uint16, v string) entry {
	return entry{tag, 2, append([]byte(v), 0), uint32(len(v) + 1)}
}

// directory writes a TIFF directory that starts at offset, with its long values behind it.
func directory(offset int, entries []entry) []byte {
	le := binary.LittleEndian
	out := le.AppendUint16(nil, uint16(len(entries)))
	valuesAt := offset + 2 + 12*len(entries) + 4
	var values []byte
	for _, e := range entries {
		out = le.AppendUint16(out, e.tag)
		out = le.AppendUint16(out, e.typ)
		out = le.AppendUint32(out, e.count)
		if len(e.value) <= 4 {
			out = append(out, append(append([]byte{}, e.value...), 0, 0, 0, 0)[:4]...)
			continue
		}
		out = le.AppendUint32(out, uint32(valuesAt+len(values)))
		values = append(values, e.value...)
	}
	return append(le.AppendUint32(out, 0), values...)
}

// tiffWith returns EXIF data with an orientation and a capture time.
func tiffWith(orientation uint16, date, fraction string) []byte {
	header := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	main := func(exifAt uint32) []entry {
		return []entry{short(0x0112, orientation), {0x8769, 4, binary.LittleEndian.AppendUint32(nil, exifAt), 1}}
	}
	exifAt := len(header) + len(directory(len(header), main(0)))
	out := append(append([]byte{}, header...), directory(len(header), main(uint32(exifAt)))...)
	return append(out, directory(exifAt, []entry{ascii(0x9003, date), ascii(0x9291, fraction)})...)
}

func jpegWith(t *testing.T, width, height int, tiff []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height)), nil))
	data := buf.Bytes()
	if tiff == nil {
		return data
	}
	segment := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(tiff)+8))
	segment = append(append(segment, "Exif\x00\x00"...), tiff...)
	return append(append(append([]byte{}, data[:2]...), segment...), data[2:]...)
}

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func box(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8))
	return append(append(out, kind...), body...)
}

// cr3With returns a CR3 file whose preview has no date, as Canon writes it.
func cr3With(preview, exifDirectory []byte) []byte {
	previewUUID := []byte{0xea, 0xf4, 0x2b, 0x5e, 0x1c, 0x98, 0x4b, 0x88, 0xb9, 0xfb, 0xb7, 0xdc, 0x40, 0x6e, 0x4d, 0x16}
	metadataUUID := []byte{0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0, 0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48}
	header := make([]byte, 16)
	binary.BigEndian.PutUint32(header[12:], uint32(len(preview)))
	prvw := box("PRVW", header, preview)
	return bytes.Join([][]byte{
		box("ftyp", []byte("crx \x00\x00\x01\x00crx ")),
		box("moov", box("uuid", metadataUUID, box("CMT2", exifDirectory))),
		box("uuid", previewUUID, make([]byte, 8), prvw),
	}, nil)
}

func TestRead(t *testing.T) {
	var pngPhoto bytes.Buffer
	require.NoError(t, png.Encode(&pngPhoto, image.NewGray(image.Rect(0, 0, 30, 20))))
	const date = "2026:05:01 14:03:09"
	const taken = "2026-05-01T14:03:09.25"

	tests := []struct {
		name string
		file string
		data []byte
		want Info
	}{
		{"upright JPEG", "a.jpg", jpegWith(t, 60, 40, tiffWith(1, date, "25")), Info{taken, 60, 40, 1}},
		{"JPEG on its side", "a.JPG", jpegWith(t, 60, 40, tiffWith(6, date, "25")), Info{taken, 40, 60, 6}},
		{"JPEG without EXIF", "a.jpeg", jpegWith(t, 60, 40, nil), Info{Width: 60, Height: 40}},
		{"damaged EXIF", "a.jpg", jpegWith(t, 60, 40, []byte("II*\x00\xff\xff\xff\xff")), Info{Width: 60, Height: 40}},
		{"PNG", "a.png", pngPhoto.Bytes(), Info{Width: 30, Height: 20}},
		{"date of a damaged picture", "a.jpg", jpegWith(t, 60, 40, tiffWith(1, date, "25"))[:140], Info{TakenAt: taken, Orientation: 1}},
		{"JPEG named HEIC", "a.heic", jpegWith(t, 60, 40, tiffWith(1, date, "25")), Info{taken, 60, 40, 1}},
		{"CR3 without any date", "a.cr3", cr3With(jpegWith(t, 60, 40, nil), nil), Info{Width: 60, Height: 40}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Read(write(t, tt.file, tt.data))
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRead_CR3Date(t *testing.T) {
	// CMT2 is a TIFF structure whose first directory is the Exif one.
	cmt2 := append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0},
		directory(8, []entry{ascii(0x9003, "2026:05:01 14:03:09"), ascii(0x9291, "25")})...)
	got, err := Read(write(t, "a.cr3", cr3With(jpegWith(t, 60, 40, nil), cmt2)))
	require.NoError(t, err)
	assert.Equal(t, Info{TakenAt: "2026-05-01T14:03:09.25", Width: 60, Height: 40}, got)
}

func TestRead_HEIC(t *testing.T) {
	got, err := Read(filepath.Join("..", "heic", "testdata", "orientation-6.heic"))
	require.NoError(t, err)
	assert.Equal(t, 192, got.Width)
	assert.Equal(t, 320, got.Height)
}

func TestRead_Nothing(t *testing.T) {
	for _, name := range []string{"a.jpg", "a.cr3", "a.nef", "a.raf", "a.heic"} {
		_, err := Read(write(t, name, []byte("not a photo")))
		assert.Error(t, err, name)
	}
	_, err := Read(filepath.Join(t.TempDir(), "missing.jpg"))
	assert.Error(t, err)
}

// failingFile cannot be read from failFrom on, like a photo on a drive that was pulled.
type failingFile struct {
	*os.File
	failFrom int64
}

func (f failingFile) ReadAt(p []byte, off int64) (int, error) {
	if off+int64(len(p)) > f.failFrom {
		return 0, &fs.PathError{Op: "read", Path: f.Name(), Err: errors.New("input/output error")}
	}
	return f.File.ReadAt(p, off)
}

func TestRead_FailedReadIsNotAResult(t *testing.T) {
	path := write(t, "a.jpg", jpegWith(t, 60, 40, tiffWith(1, "2026:05:01 14:03:09", "25")))
	original := openFile
	t.Cleanup(func() { openFile = original })
	// The size in the header can still be read, the date cannot.
	openFile = func(path string) (file, error) {
		f, err := os.Open(path)
		return failingFile{f, 12}, err
	}
	got, err := Read(path)
	require.Error(t, err)
	assert.Equal(t, Info{}, got)
}

func TestTakenAt(t *testing.T) {
	tiff := tiffWith(1, "2026:05:01 14:03:09", "25")
	for name, data := range map[string][]byte{
		"a.jpg": jpegWith(t, 60, 40, tiff),
		"a.cr3": cr3With(jpegWith(t, 60, 40, nil), tiff),
		"a.nef": tiff,
	} {
		got, err := TakenAt(write(t, name, data))
		require.NoError(t, err, name)
		assert.Equal(t, "2026-05-01T14:03:09.25", got, name)
	}

	got, err := TakenAt(write(t, "plain.jpg", jpegWith(t, 60, 40, nil)))
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = TakenAt(filepath.Join(t.TempDir(), "missing.jpg"))
	assert.Error(t, err)
}

// rw2With returns a Panasonic RW2 file, whose date is only in its preview.
func rw2With(preview []byte) []byte {
	out := []byte{'I', 'I', 0x55, 0, 8, 0, 0, 0}
	return append(out, directory(len(out), []entry{{0x002E, 7, preview, uint32(len(preview))}})...)
}

func TestTakenAt_DateOnlyInThePreview(t *testing.T) {
	preview := jpegWith(t, 60, 40, tiffWith(1, "2026:05:01 14:03:09", "25"))
	got, err := TakenAt(write(t, "a.rw2", rw2With(preview)))
	require.NoError(t, err)
	assert.Equal(t, "2026-05-01T14:03:09.25", got)
}
