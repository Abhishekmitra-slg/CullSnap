package shots

import (
	"context"
	"cullsnap/internal/shots/shotstest"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeBytes(t *testing.T, path string, content []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, content, 0o644))
}

func TestStillIdentifier(t *testing.T) {
	note := shotstest.AppleMakerNote(binary.BigEndian, shotstest.LiveID)
	tests := []struct {
		name    string
		content []byte
		want    string
	}{
		{"JPEG", shotstest.LiveJPEG(t, shotstest.LiveID), shotstest.LiveID},
		{"little endian", shotstest.AppleMakerNote(binary.LittleEndian, shotstest.LiveID), shotstest.LiveID},
		{"across a chunk boundary", append(make([]byte, stillChunk-4), note...), shotstest.LiveID},
		{"after a header without a directory", append([]byte(makerNoteHeader+"nothing here"), note...), shotstest.LiveID},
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
	whole := shotstest.LiveMOV(shotstest.LiveID, nil)
	tooLong := slices.Clone(whole)
	binary.BigEndian.PutUint32(tooLong, 1<<31)
	tests := []struct {
		name    string
		content []byte
		want    string
	}{
		{"QuickTime", whole, shotstest.LiveID},
		{"meta with a version", shotstest.LiveMOV(shotstest.LiveID, []byte{0, 0, 0, 0}), shotstest.LiveID},
		{"meta in the user data", shotstest.InUserData(shotstest.LiveID), shotstest.LiveID},
		{"ordinary video", slices.Concat(shotstest.Box("ftyp", []byte("qt  ")), shotstest.Box("moov", shotstest.Box("mvhd", make([]byte, 100)))), ""},
		{"empty identifier", shotstest.LiveMOV("", nil), ""},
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
	for _, whole := range [][]byte{shotstest.LiveMOV(shotstest.LiveID, nil), shotstest.AppleMakerNote(binary.BigEndian, shotstest.LiveID)} {
		for i := range whole {
			damaged := slices.Clone(whole)
			damaged[i] = 0xFF
			writeBytes(t, path, damaged)
			_, _ = videoIdentifier(path)
			_, _ = stillIdentifier(path)
		}
	}
}

func TestAttachLiveVideos_Cancelled(t *testing.T) {
	dir := t.TempDir()
	still, video := filepath.Join(dir, "IMG_1.JPG"), filepath.Join(dir, "IMG_1.MOV")
	writeBytes(t, still, shotstest.LiveJPEG(t, shotstest.LiveID))
	writeBytes(t, video, shotstest.LiveMOV(shotstest.LiveID, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := attachLiveVideos(ctx, []*Shot{{Photo: still}}, nil, []string{video})
	require.ErrorIs(t, err, context.Canceled)
}

func TestAttachLiveVideos_EditFileIsAttachedOnce(t *testing.T) {
	dir := t.TempDir()
	still := filepath.Join(dir, "IMG_1.JPG")
	upper, lower := filepath.Join(dir, "IMG_1.MOV"), filepath.Join(dir, "img_1.mov")
	writeBytes(t, still, shotstest.LiveJPEG(t, shotstest.LiveID))
	writeBytes(t, upper, shotstest.LiveMOV(shotstest.LiveID, nil))
	writeBytes(t, lower, shotstest.LiveMOV(shotstest.LiveID, nil))
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Skip("the file system ignores the case of names")
	}
	tests := []struct{ name, edit string }{
		{"edits of one of two videos", upper + ".xmp"},
		{"edits that could belong to either", filepath.Join(dir, "Img_1.Mov.xmp")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			photo := &Shot{Photo: still}
			rest, _, err := attachLiveVideos(context.Background(), []*Shot{photo}, []string{tt.edit}, []string{upper, lower})
			require.NoError(t, err)
			want := []string{upper, lower}
			if tt.edit == upper+".xmp" {
				want = append(want, tt.edit)
				assert.Empty(t, rest)
			}
			assert.ElementsMatch(t, want, slices.Concat(photo.LiveVideos, photo.Sidecars))
		})
	}
}

func TestMatchLiveVideos_UnreadableStillIsAmbiguous(t *testing.T) {
	dir := t.TempDir()
	still, video := filepath.Join(dir, "IMG_1.JPG"), filepath.Join(dir, "IMG_1.MOV")
	writeBytes(t, still, shotstest.LiveJPEG(t, shotstest.LiveID))
	writeBytes(t, video, shotstest.LiveMOV(shotstest.LiveID, nil))
	photos := []*Shot{{Photo: still}, {Photo: filepath.Join(dir, "IMG_1.HEIC")}} // the HEIC cannot be read
	assert.Empty(t, matchLiveVideos(photos, []string{video}))
	assert.Len(t, matchLiveVideos(photos[:1], []string{video}), 1)
}
