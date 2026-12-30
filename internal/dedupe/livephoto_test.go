package dedupe

import (
	"context"
	"cullsnap/internal/shots/shotstest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeBytes(t *testing.T, path string, content []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, content, 0o644))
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
	still := shotstest.LiveJPEG(t, shotstest.LiveID)
	video := shotstest.LiveMOV(shotstest.LiveID, nil)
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
			map[string][]byte{"IMG_1.jpg": shotstest.LiveJPEG(t, strings.ToLower(shotstest.LiveID)), "img_1.mov": video},
			map[string][]string{"IMG_1.jpg": {"img_1.mov"}},
		},
		{
			"same name, another identifier",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": shotstest.LiveMOV(shotstest.OtherID, nil)},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"ordinary video with the same name",
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": []byte("holiday video")},
			map[string][]string{"IMG_1.JPG": {}},
		},
		{
			"ordinary photo with the same name as a Live Photo video",
			map[string][]byte{"IMG_1.JPG": shotstest.LiveJPEG(t, ""), "IMG_1.MOV": video},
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
			map[string][]byte{"IMG_1.JPG": still, "IMG_1.jpeg": shotstest.LiveJPEG(t, shotstest.OtherID), "IMG_1.MOV": video},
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
	writeBytes(t, filepath.Join(dir, "IMG_1.JPG"), shotstest.LiveJPEG(t, shotstest.LiveID))
	target := filepath.Join(elsewhere, "video.mov")
	writeBytes(t, target, shotstest.LiveMOV(shotstest.LiveID, nil))
	if err := os.Symlink(target, filepath.Join(dir, "IMG_1.MOV")); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	assert.Empty(t, scanFiles(t, dir)["IMG_1.JPG"])
}
