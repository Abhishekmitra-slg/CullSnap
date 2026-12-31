package export

import (
	"bytes"
	"cullsnap/internal/shots/shotstest"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// datedJPEG returns a JPEG whose camera recorded date, as "2026:05:01 14:03:09".
func datedJPEG(t *testing.T, date string) []byte {
	t.Helper()
	le := binary.LittleEndian
	// A header, a directory that points at the EXIF one, and that one with the date.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	tiff = le.AppendUint16(tiff, 0x8769)
	tiff = le.AppendUint16(tiff, 4)
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint32(tiff, 26)
	tiff = le.AppendUint32(tiff, 0)
	tiff = le.AppendUint16(tiff, 1)
	tiff = le.AppendUint16(tiff, 0x9003)
	tiff = le.AppendUint16(tiff, 2)
	tiff = le.AppendUint32(tiff, uint32(len(date)+1))
	tiff = le.AppendUint32(tiff, 44)
	tiff = le.AppendUint32(tiff, 0)
	tiff = append(append(tiff, date...), 0)

	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	data := picture.Bytes()
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(tiff)+8))
	segment = append(append(segment, "Exif\x00\x00"...), tiff...)
	return append(append(append([]byte{}, data[:2]...), segment...), data[2:]...)
}

func TestShots_DatePrefix(t *testing.T) {
	options := Options{Sidecars: true, LiveVideo: true, RAW: true, DatePrefix: true}
	day := taken.Local().Format("2006-01-02") + "_"

	t.Run("all files of a shot get the camera's date", func(t *testing.T) {
		src := t.TempDir()
		put(t, src, "a.CR3", "a.xmp", "a.CR3.xmp", "a.JPG.xmp")
		require.NoError(t, os.WriteFile(filepath.Join(src, "a.JPG"), datedJPEG(t, "2026:05:01 14:03:09"), 0o600))
		dest := t.TempDir()

		result := export(t, src, picks(src, "a.JPG"), dest, options)

		assert.Empty(t, result.Failures)
		assert.ElementsMatch(t, []string{
			"2026-05-01_a.JPG", "2026-05-01_a.CR3", "2026-05-01_a.xmp", "2026-05-01_a.CR3.xmp", "2026-05-01_a.JPG.xmp",
		}, destNames(t, dest))
	})

	t.Run("without a camera date the file's date is used", func(t *testing.T) {
		src := t.TempDir()
		put(t, src, "plain.jpg", "clip.MP4")
		dest := t.TempDir()

		export(t, src, picks(src, "plain.jpg", "clip.MP4"), dest, options)

		assert.ElementsMatch(t, []string{day + "plain.jpg", day + "clip.MP4"}, destNames(t, dest))
	})

	// The video's own file is of another day than the camera recorded for the still.
	putDatedLive := func(t *testing.T, src string) {
		t.Helper()
		still := append(datedJPEG(t, "2026:05:01 14:03:09"), shotstest.AppleMakerNote(binary.BigEndian, shotstest.LiveID)...)
		require.NoError(t, os.WriteFile(filepath.Join(src, "live.JPG"), still, 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(src, "live.MOV"), shotstest.LiveMOV(shotstest.LiveID, nil), 0o600))
		require.NoError(t, os.Chtimes(filepath.Join(src, "live.MOV"), taken, taken))
	}

	for name, tt := range map[string]struct {
		liveVideo bool
		picked    []string
		want      []string
	}{
		"a Live Photo":                             {true, []string{"live.JPG"}, []string{"2026-05-01_live.JPG", "2026-05-01_live.MOV"}},
		"a video exported on its own":              {false, []string{"live.JPG", "live.MOV"}, []string{"2026-05-01_live.JPG", "2026-05-01_live.MOV"}},
		"a Live Photo's video without its picture": {true, []string{"live.MOV"}, []string{"2026-05-01_live.MOV"}},
	} {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			putDatedLive(t, src)
			dest := t.TempDir()

			result := export(t, src, picks(src, tt.picked...), dest, Options{LiveVideo: tt.liveVideo, DatePrefix: true})

			assert.Empty(t, result.Failures)
			assert.ElementsMatch(t, tt.want, destNames(t, dest))
		})
	}

	t.Run("a name that has the date keeps it once", func(t *testing.T) {
		src := t.TempDir()
		put(t, src, day+"plain.jpg")
		dest := t.TempDir()

		export(t, src, picks(src, day+"plain.jpg"), dest, options)

		assert.Equal(t, []string{day + "plain.jpg"}, destNames(t, dest))
	})

	t.Run("a taken name is numbered", func(t *testing.T) {
		src := t.TempDir()
		put(t, src, "plain.jpg", "plain.xmp")
		dest := t.TempDir()

		export(t, src, picks(src, "plain.jpg"), dest, options)
		export(t, src, picks(src, "plain.jpg"), dest, options)

		assert.ElementsMatch(t, []string{
			day + "plain.jpg", day + "plain.xmp", day + "plain_1.jpg", day + "plain_1.xmp",
		}, destNames(t, dest))
	})

	t.Run("off keeps the names", func(t *testing.T) {
		src := t.TempDir()
		put(t, src, "plain.jpg")
		dest := t.TempDir()

		export(t, src, picks(src, "plain.jpg"), dest, DefaultOptions())

		assert.Equal(t, []string{"plain.jpg"}, destNames(t, dest))
	})
}
