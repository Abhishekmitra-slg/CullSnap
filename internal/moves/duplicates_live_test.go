package moves

import (
	"bytes"
	"context"
	"cullsnap/internal/raw"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// newLiveFolder creates one Live Photo per name, all showing the same picture. The
// files hold only what pairing reads; internal/dedupe tests the formats.
func newLiveFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			img.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 2), 90, 255})
		}
	}
	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, img, nil))

	be := binary.BigEndian
	box := func(kind string, content ...[]byte) []byte {
		body := bytes.Join(content, nil)
		return append(append(be.AppendUint32(nil, uint32(len(body)+8)), kind...), body...)
	}
	const key = "com.apple.quicktime.content.identifier"
	for i, name := range names {
		id := "4C3A9F1E-7B2D-4E58-9A31-0D6F2B8C1A7" + string(rune('0'+i))

		// A maker note with the identifier as its only entry, in a JPEG comment.
		note := []byte("Apple iOS\x00\x00\x01MM\x00\x01\x00\x11\x00\x02")
		note = be.AppendUint32(note, uint32(len(id)+1))
		note = be.AppendUint32(note, 32)
		note = append(append(be.AppendUint32(note, 0), id...), 0)
		still := append([]byte{0xFF, 0xD8, 0xFF, 0xFE}, be.AppendUint16(nil, uint16(len(note)+2))...)
		still = append(append(still, note...), picture.Bytes()[2:]...)

		entry := append(append(be.AppendUint32(nil, uint32(len(key)+8)), "mdta"...), key...)
		video := box("moov", box("meta",
			box("hdlr", make([]byte, 25)),
			box("keys", make([]byte, 4), be.AppendUint32(nil, 1), entry),
			box("ilst", box("\x00\x00\x00\x01", box("data", make([]byte, 8), []byte(id))))))

		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".JPG"), still, 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".MOV"), video, 0o644))
	}
	return dir
}

func TestDuplicates_LivePhotosStayTogetherThroughMoveRerunAndUndo(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newLiveFolder(t, "IMG_1", "IMG_2", "IMG_3")
	ctx := context.Background()
	before := snapshot(t, dir)

	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Len(t, res.DuplicateGroups, 1)
	require.Zero(t, res.NotCompared)
	group := res.DuplicateGroups[0]
	require.Len(t, group.Keep.Sidecars, 1)
	require.Len(t, group.Duplicates, 2)
	paths := proposedPaths(res)
	require.Len(t, paths, 4, "two photos with their videos")

	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	require.Len(t, moved.Moved, 4)
	for _, m := range moved.Moved {
		require.Equal(t, filepath.Join(dir, "duplicates", filepath.Base(m.OriginalPath)), m.MovedPath)
	}

	res, err = a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	require.Empty(t, res.DuplicateGroups, "a re-run must propose nothing")

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Equal(t, 4, undone.Restored)
	require.Equal(t, before, snapshot(t, dir))
}

// The page need not know of every file of a photo: a move takes them all.
func TestMoveDuplicates_TakesTheVideoOfALivePhotoAlong(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newLiveFolder(t, "IMG_1", "IMG_2")
	res, err := a.findDuplicates(context.Background(), dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	require.Len(t, paths, 2)

	moved, err := a.moveDuplicates(context.Background(), dir, paths[:1], noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	require.Len(t, moved.Moved, 2)
	require.NoFileExists(t, paths[1])
}

// A taken name numbers every file of the photo, the edits of its video included, so
// that undo still finds them together.
func TestDuplicates_LivePhotoKeepsOneNameThroughCollisionAndUndo(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newLiveFolder(t, "IMG_1", "IMG_2")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "IMG_2.MOV.xmp"), []byte("edits"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "duplicates"), 0o755))
	for _, name := range []string{"IMG_1.MOV", "IMG_2.MOV"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "duplicates", name), []byte("older"), 0o644))
	}
	ctx := context.Background()
	before := snapshot(t, dir)

	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	require.Len(t, moved.Moved, len(paths))
	for _, m := range moved.Moved {
		// "IMG_2.MOV.xmp" becomes "IMG_2_1.MOV.xmp".
		stem, ext := raw.SplitShotPath(filepath.Base(m.OriginalPath))
		require.Equal(t, filepath.Join(dir, "duplicates", stem+"_1"+ext), m.MovedPath)
	}

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Empty(t, undone.Errors)
	require.Empty(t, undone.Renamed)
	require.Equal(t, len(paths), undone.Restored)
	require.Equal(t, before, snapshot(t, dir))
}

// When the old name of the video is taken at undo time, the whole photo gets the
// same new name.
func TestDuplicates_LivePhotoRestoresUnderOneNewName(t *testing.T) {
	a, _ := newDuplicatesApp(t)
	dir := newLiveFolder(t, "IMG_1", "IMG_2")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "IMG_2.MOV.xmp"), []byte("edits"), 0o644))
	ctx := context.Background()

	res, err := a.findDuplicates(ctx, dir, 8, noProgress)
	require.NoError(t, err)
	paths := proposedPaths(res)
	moved, err := a.moveDuplicates(ctx, dir, paths, noProgress)
	require.NoError(t, err)
	require.Empty(t, moved.Errors)
	stem, _ := raw.SplitShotPath(paths[0])
	require.NoError(t, os.WriteFile(stem+".MOV", []byte("newer"), 0o644))

	undone, err := a.undoDuplicateMove(ctx, dir, noProgress)
	require.NoError(t, err)
	require.Empty(t, undone.Errors)
	require.Len(t, undone.Renamed, len(paths))
	for _, path := range paths {
		old, ext := raw.SplitShotPath(path)
		require.FileExists(t, old+"_1"+ext)
	}
}
