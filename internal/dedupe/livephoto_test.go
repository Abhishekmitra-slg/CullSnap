package dedupe

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	liveID  = "4C3A9F1E-7B2D-4E58-9A31-0D6F2B8C1A77"
	otherID = "00000000-1111-2222-3333-444444444444"
)

// appleMakerNote builds the maker note of an iPhone photo with one entry.
func appleMakerNote(order binary.AppendByteOrder, id string) []byte {
	mark := "MM"
	if order == binary.LittleEndian {
		mark = "II"
	}
	const valueAt = 16 + 12 + 4
	note := append([]byte("Apple iOS\x00\x00\x01"), mark...)
	note = order.AppendUint16(note, 1)
	note = order.AppendUint16(note, tagContentIdentifier)
	note = order.AppendUint16(note, 2)                 // ASCII
	note = order.AppendUint32(note, uint32(len(id)+1)) //nolint:gosec // short test string
	note = order.AppendUint32(note, valueAt)
	note = order.AppendUint32(note, 0) // no next directory
	return append(append(note, id...), 0)
}

// liveJPEG builds a JPEG whose EXIF data holds the maker note of a Live Photo.
func liveJPEG(t *testing.T, id string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 90, 80))
	for y := range 80 {
		for x := range 90 {
			img.Set(x, y, color.RGBA{uint8(x * 2), uint8(y * 3), 90, 255}) //nolint:gosec // small values
		}
	}
	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, img, nil))

	note := appleMakerNote(binary.BigEndian, id)
	be := binary.BigEndian
	// A TIFF structure with the EXIF directory, which holds only the maker note.
	tiff := []byte("MM\x00*")
	tiff = be.AppendUint32(tiff, 8)
	tiff = be.AppendUint16(tiff, 1)
	tiff = be.AppendUint16(tiff, 0x8769) // EXIF directory
	tiff = be.AppendUint16(tiff, 4)
	tiff = be.AppendUint32(tiff, 1)
	tiff = be.AppendUint32(tiff, 26)
	tiff = be.AppendUint32(tiff, 0)
	tiff = be.AppendUint16(tiff, 1)
	tiff = be.AppendUint16(tiff, 0x927C) // maker note
	tiff = be.AppendUint16(tiff, 7)
	tiff = be.AppendUint32(tiff, uint32(len(note))) //nolint:gosec // short test data
	tiff = be.AppendUint32(tiff, 44)
	tiff = be.AppendUint32(tiff, 0)
	tiff = append(tiff, note...)

	segment := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = be.AppendUint16(out, uint16(len(segment)+2)) //nolint:gosec // short test data
	out = append(out, segment...)
	return append(out, picture.Bytes()[2:]...)
}

func box(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)+8)) //nolint:gosec // short test data
	return append(append(out, kind...), body...)
}

// liveMOV builds a video with the identifier in its metadata. version is what MP4
// puts in front of the boxes of "meta" and QuickTime leaves out.
func liveMOV(id string, version []byte) []byte {
	be := binary.BigEndian
	key := func(name string) []byte {
		out := be.AppendUint32(nil, uint32(len(name)+8)) //nolint:gosec // short test data
		return append(append(out, "mdta"...), name...)
	}
	keys := box("keys", []byte{0, 0, 0, 0}, be.AppendUint32(nil, 2),
		key("com.apple.quicktime.make"), key(contentIdentifierKey))
	item := func(index uint32, value string) []byte {
		return box(string(be.AppendUint32(nil, index)), box("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(value)))
	}
	meta := box("meta", version, box("hdlr", make([]byte, 8), []byte("mdta"), make([]byte, 13)),
		keys, box("ilst", item(1, "Apple"), item(2, id)))
	// An iPhone writes the video data first and the metadata after it.
	return slices.Concat(box("ftyp", []byte("qt  \x00\x00\x00\x00qt  ")), box("mdat", make([]byte, 1000)),
		box("moov", box("mvhd", make([]byte, 100)), meta))
}

// inUserData builds a video laid out as FFmpeg writes it.
func inUserData(id string) []byte {
	whole := liveMOV(id, []byte{0, 0, 0, 0})
	at := bytes.Index(whole, []byte("meta")) - 4
	moov := bytes.Index(whole, []byte("moov")) - 4
	return slices.Concat(whole[:moov], box("moov", box("mvhd", make([]byte, 100)), box("udta", whole[at:])))
}

func writeBytes(t *testing.T, path string, content []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, content, 0o644))
}

func TestStillIdentifier(t *testing.T) {
	note := appleMakerNote(binary.BigEndian, liveID)
	tests := []struct {
		name    string
		content []byte
		want    string
	}{
		{"JPEG", liveJPEG(t, liveID), liveID},
		{"little endian", appleMakerNote(binary.LittleEndian, liveID), liveID},
		{"across a chunk boundary", append(make([]byte, stillChunk-4), note...), liveID},
		{"after a header without a directory", append([]byte(makerNoteHeader+"nothing here"), note...), liveID},
		{"no maker note", []byte("\xff\xd8 just a photo"), ""},
		{"cut off", note[:len(note)-20], ""},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "IMG_1.HEIC")
			writeBytes(t, path, tt.content)
			got, err := stillIdentifier(path)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want == "", err != nil)
		})
	}
}

func TestVideoIdentifier(t *testing.T) {
	whole := liveMOV(liveID, nil)
	tooLong := slices.Clone(whole)
	binary.BigEndian.PutUint32(tooLong, 1<<31)
	tests := []struct {
		name    string
		content []byte
		want    string
	}{
		{"QuickTime", whole, liveID},
		{"meta with a version", liveMOV(liveID, []byte{0, 0, 0, 0}), liveID},
		{"meta in the user data", inUserData(liveID), liveID},
		{"ordinary video", slices.Concat(box("ftyp", []byte("qt  ")), box("moov", box("mvhd", make([]byte, 100)))), ""},
		{"empty identifier", liveMOV("", nil), ""},
		{"cut off", whole[:len(whole)-10], ""},
		{"box longer than the file", tooLong, ""},
		{"not a video", []byte("original video"), ""},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "IMG_1.MOV")
			writeBytes(t, path, tt.content)
			got, err := videoIdentifier(path)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want == "", err != nil)
		})
	}
}

func TestIdentifiers_DamagedFilesDoNotPanic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "damaged")
	for _, whole := range [][]byte{liveMOV(liveID, nil), appleMakerNote(binary.BigEndian, liveID)} {
		for i := range whole {
			damaged := slices.Clone(whole)
			damaged[i] = 0xFF
			writeBytes(t, path, damaged)
			_, _ = videoIdentifier(path)
			_, _ = stillIdentifier(path)
		}
	}
}

// scanFiles runs a scan and returns the files that move with each photo.
func scanFiles(t *testing.T, dir string) map[string][]string {
	t.Helper()
	groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
	require.NoError(t, err)
	files := make(map[string][]string)
	for _, g := range groups {
		for _, p := range g.Photos {
			var names []string
			for _, f := range p.Files() {
				names = append(names, filepath.Base(f))
			}
			files[names[0]] = names[1:]
		}
	}
	return files
}

func TestFindDuplicates_LivePhotos(t *testing.T) {
	still := liveJPEG(t, liveID)
	video := liveMOV(liveID, nil)
	tests := []struct {
		name  string
		files map[string][]byte
		want  map[string][]string
	}{
		{
			"video moves with its photo",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": video},
			map[string][]string{"IMG_1.JPG": {"IMG_1.MOV"}},
		},
		{
			"case of the name does not matter",
			map[string][]byte{"IMG_1.jpg": liveJPEG(t, strings.ToLower(liveID)), "img_1.mov": video},
			map[string][]string{"IMG_1.jpg": {"img_1.mov"}},
		},
		{
			"same name, another identifier",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": liveMOV(otherID, nil)},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"ordinary video with the same name",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": []byte("holiday video")},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"ordinary photo with the same name as a Live Photo video",
			map[string][]byte{"IMG_1.JPG": liveJPEG(t, ""), "IMG_1.MOV": video},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"same identifier, another name",
			map[string][]byte{"IMG_1.JPG": still, "IMG_2.MOV": video},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"edit files follow",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": video, "IMG_1.xmp": nil, "IMG_1.MOV.xmp": nil},
			map[string][]string{"IMG_1.JPG": {"IMG_1.MOV", "IMG_1.MOV.xmp", "IMG_1.xmp"}},
		},
		{
			"edit file stays when an unpaired video shares the name",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": []byte("holiday video"), "IMG_1.xmp": nil},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"two photos could own the video",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.jpeg": still, "IMG_1.MOV": video},
			map[string][]string{"IMG_1.JPG": {}, "IMG_1.jpeg": {}},
		},
		{
			"only one of two photos matches",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.jpeg": liveJPEG(t, otherID), "IMG_1.MOV": video},
			map[string][]string{"IMG_1.JPG": {"IMG_1.MOV"}, "IMG_1.jpeg": {}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				writeBytes(t, filepath.Join(dir, name), content)
			}
			got := scanFiles(t, dir)
			require.Len(t, got, len(tt.want))
			for photo, files := range tt.want {
				assert.ElementsMatch(t, files, got[photo], photo)
			}
		})
	}
}

func TestFindDuplicates_LinkedVideoStays(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	writeBytes(t, filepath.Join(dir, "IMG_1.JPG"), liveJPEG(t, liveID))
	target := filepath.Join(elsewhere, "video.mov")
	writeBytes(t, target, liveMOV(liveID, nil))
	if err := os.Symlink(target, filepath.Join(dir, "IMG_1.MOV")); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	assert.Empty(t, scanFiles(t, dir)["IMG_1.JPG"])
}

func TestAttachLiveVideos_Cancelled(t *testing.T) {
	dir := t.TempDir()
	still, video := filepath.Join(dir, "IMG_1.JPG"), filepath.Join(dir, "IMG_1.MOV")
	writeBytes(t, still, liveJPEG(t, liveID))
	writeBytes(t, video, liveMOV(liveID, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := attachLiveVideos(ctx, []*PhotoInfo{{Path: still}}, nil, []string{video})
	require.ErrorIs(t, err, context.Canceled)
}

func TestAttachLiveVideos_EditFileIsAttachedOnce(t *testing.T) {
	dir := t.TempDir()
	still := filepath.Join(dir, "IMG_1.JPG")
	upper, lower := filepath.Join(dir, "IMG_1.MOV"), filepath.Join(dir, "img_1.mov")
	writeBytes(t, still, liveJPEG(t, liveID))
	writeBytes(t, upper, liveMOV(liveID, nil))
	writeBytes(t, lower, liveMOV(liveID, nil))
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Skip("the file system ignores the case of names")
	}
	tests := []struct{ name, edit string }{
		{"edits of one of two videos", upper + ".xmp"},
		{"edits that could belong to either", filepath.Join(dir, "Img_1.Mov.xmp")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			photo := &PhotoInfo{Path: still}
			rest, _, err := attachLiveVideos(context.Background(), []*PhotoInfo{photo}, []string{tt.edit}, []string{upper, lower})
			require.NoError(t, err)
			want := []string{upper, lower}
			if tt.edit == upper+".xmp" {
				want = append(want, tt.edit)
				assert.Empty(t, rest)
			}
			assert.ElementsMatch(t, want, photo.Sidecars)
		})
	}
}

func TestMatchLiveVideos_UnreadableStillIsAmbiguous(t *testing.T) {
	dir := t.TempDir()
	still, video := filepath.Join(dir, "IMG_1.JPG"), filepath.Join(dir, "IMG_1.MOV")
	writeBytes(t, still, liveJPEG(t, liveID))
	writeBytes(t, video, liveMOV(liveID, nil))
	photos := []*PhotoInfo{{Path: still}, {Path: filepath.Join(dir, "IMG_1.HEIC")}} // the HEIC cannot be read
	assert.Empty(t, matchLiveVideos(photos, []string{video}))
	assert.Len(t, matchLiveVideos(photos[:1], []string{video}), 1)
}
