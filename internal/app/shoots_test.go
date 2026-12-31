package app

import (
	"cullsnap/internal/model"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	cullImage "cullsnap/internal/image"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newShootsApp(t *testing.T) *App {
	t.Helper()
	a, _ := newRunningApp(t)
	return a
}

func writeFileAt(t *testing.T, path string, modified time.Time) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	require.NoError(t, os.Chtimes(path, modified, modified))
}

func TestGetRecentShootsDescribesFoldersWithoutLookingAtThem(t *testing.T) {
	a := newShootsApp(t)
	thumbs, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = thumbs

	dir := t.TempDir()
	first := time.Date(2025, 5, 3, 10, 0, 0, 0, time.UTC)
	writeFileAt(t, filepath.Join(dir, "a.mp4"), first)
	writeFileAt(t, filepath.Join(dir, "b.jpg"), first.Add(time.Hour))

	_, err = a.ScanDirectory(dir, "scan-1")
	require.NoError(t, err)

	// The photo stands for the folder, not the video that comes before it.
	cover := filepath.Join(thumbs.CacheDir(), cullImage.ThumbName(filepath.Join(dir, "b.jpg"), first.Add(time.Hour)))
	require.NoError(t, os.WriteFile(cover, []byte("jpeg"), 0o600))
	// The folder goes away, as an unplugged drive does.
	require.NoError(t, os.RemoveAll(dir))

	shoots, err := a.GetRecentShoots()
	require.NoError(t, err)
	require.Len(t, shoots, 1)
	assert.Equal(t, dir, shoots[0].Path)
	assert.Equal(t, 2, shoots[0].Photos)
	assert.Equal(t, cover, shoots[0].Cover)
	date, err := time.Parse(time.RFC3339, shoots[0].Date)
	require.NoError(t, err)
	assert.True(t, date.Equal(first), "got %s", date)
}

func TestGetRecentShootsOfAFolderWithoutSummaryAndTheLimit(t *testing.T) {
	a := newShootsApp(t)
	for range maxRecentShoots + 3 {
		require.NoError(t, a.store.AddRecent(filepath.Join(t.TempDir(), "shoot")))
	}

	shoots, err := a.GetRecentShoots()

	require.NoError(t, err)
	require.Len(t, shoots, maxRecentShoots)
	assert.Equal(t, -1, shoots[0].Photos)
	assert.Empty(t, shoots[0].Date)
	assert.Empty(t, shoots[0].Cover)
}

func TestDroppedFolder(t *testing.T) {
	a := newShootsApp(t)
	dir := t.TempDir()
	sub := filepath.Join(dir, "shoot")
	require.NoError(t, os.Mkdir(sub, 0o700))
	photo := filepath.Join(dir, "IMG_1.JPG")
	text := filepath.Join(dir, "notes.txt")
	writeFileAt(t, photo, time.Now())
	writeFileAt(t, text, time.Now())

	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{"a folder", []string{sub}, sub},
		{"a photo opens its folder", []string{photo}, dir},
		{"a folder wins over a photo", []string{photo, sub}, sub},
		{"a text file", []string{text}, ""},
		{"a text file and a photo", []string{text, photo}, dir},
		{"a path that is gone", []string{filepath.Join(dir, "gone")}, ""},
		{"a relative path", []string{"shoot"}, ""},
		{"nothing", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := a.DroppedFolder(tt.paths)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestKeysHintStaysClosed(t *testing.T) {
	a := newShootsApp(t)

	shown, err := a.ShouldShowKeysHint()
	require.NoError(t, err)
	assert.True(t, shown)

	require.NoError(t, a.CloseKeysHint())
	shown, err = a.ShouldShowKeysHint()
	require.NoError(t, err)
	assert.False(t, shown)
}

func TestDroppedFolderFollowsALinkAndRefusesTheRootOfTheDisk(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there, and \"/\" is no folder")
	}
	a := newShootsApp(t)
	target, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	writeFileAt(t, filepath.Join(target, "a.jpg"), time.Now())
	links := t.TempDir()
	link := filepath.Join(links, "link")
	require.NoError(t, os.Symlink(target, link))
	rootLink := filepath.Join(links, "disk")
	require.NoError(t, os.Symlink("/", rootLink))

	for name, test := range map[string]struct {
		dropped []string
		want    string
	}{
		"a link to a folder":          {[]string{link}, target},
		"a photo seen through a link": {[]string{filepath.Join(link, "a.jpg")}, target},
		"the root":                    {[]string{"/"}, ""},
		"a link to the root":          {[]string{rootLink}, ""},
		"a folder after the root":     {[]string{"/", target}, target},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := a.DroppedFolder(test.dropped)
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}

func TestShootSummaryCountsAPairAsOnePhoto(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		pairs int
	}{
		{"a RAW and its JPEG", []string{"a.CR3", "a.jpg", "b.jpg"}, 1},
		{"a RAW and its HEIC", []string{"a.dng", "A.heic"}, 1},
		{"a RAW with JPEG and HEIC", []string{"a.nef", "a.jpg", "a.heic"}, 1},
		{"two RAW files of a name", []string{"a.nef", "a.dng", "a.jpg"}, 0},
		{"two JPEGs of a name", []string{"a.nef", "a.jpg", "a.jpeg"}, 0},
		{"a video and a PNG", []string{"a.mov", "a.png", "a.cr3"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var summary shootSummary
			for _, name := range tt.files {
				summary.add([]model.Photo{{Path: filepath.Join("shoot", name)}})
			}
			assert.Equal(t, tt.pairs, summary.pairs())
			assert.Equal(t, len(tt.files), summary.Photos)
		})
	}
}

func TestShowsPairsUnlessSwitchedOff(t *testing.T) {
	a := newShootsApp(t)
	assert.True(t, a.showsPairs())
	require.NoError(t, a.SaveLayout(`{"pairs":false}`))
	assert.False(t, a.showsPairs())
}
