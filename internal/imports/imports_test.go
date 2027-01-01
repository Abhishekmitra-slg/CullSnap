package imports

import (
	"cullsnap/internal/logger"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

var foldsCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(parts...)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	return dir
}

// symlink skips the test where Windows does not permit links.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("links are not permitted:", err)
		}
		t.Fatal(err)
	}
}

func TestCheckFolder(t *testing.T) {
	root := t.TempDir()
	home := mkdir(t, root, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	config := mkdir(t, home, "config")
	cache := mkdir(t, root, "Cache")
	missing := filepath.Join(home, "runtime", "deeper") // does not exist yet
	forbidden := []string{config, cache, missing, ""}

	pictures := mkdir(t, home, "Pictures")
	file := filepath.Join(pictures, "a.jpg")
	require.NoError(t, os.WriteFile(file, []byte("a"), 0o600))

	tests := []struct {
		name    string
		dir     string
		wantErr string // "" means accepted
	}{
		{name: "ordinary folder", dir: pictures},
		{name: "home holds forbidden folders but is allowed", dir: home},
		{name: "sibling with the same prefix", dir: mkdir(t, root, "Cache-old")},
		{name: "relative", dir: "Pictures", wantErr: "full path"},
		{name: "empty", dir: "", wantErr: "full path"},
		{name: "not existing", dir: filepath.Join(root, "nowhere"), wantErr: "does not exist"},
		{name: "a file", dir: file, wantErr: "not a folder"},
		{name: "file system root", dir: filepath.VolumeName(root) + string(filepath.Separator), wantErr: "whole drive"},
		{name: "forbidden folder itself", dir: cache, wantErr: "can be deleted"},
		{name: "inside a forbidden folder", dir: mkdir(t, config, "photos"), wantErr: "can be deleted"},
		{name: "contains a forbidden folder", dir: root, wantErr: "contains"},
		{name: "contains a forbidden folder that does not exist yet", dir: mkdir(t, home, "runtime"), wantErr: "contains"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckFolder(tt.dir, forbidden)
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}

	entries, err := os.ReadDir(pictures)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "the write test must leave nothing behind")
}

func TestCheckFolderCase(t *testing.T) {
	if !foldsCase {
		t.Skip("names that differ in case are different folders here")
	}
	root := t.TempDir()
	forbidden := []string{filepath.Join(root, "CACHE", "new")} // does not exist yet
	dir := mkdir(t, root, "cache", "new", "photos")
	assert.ErrorContains(t, CheckFolder(dir, forbidden), "can be deleted")
}

func TestCheckFolderLinks(t *testing.T) {
	root := t.TempDir()
	cache := mkdir(t, root, "cache")
	inCache := mkdir(t, cache, "photos")
	pictures := mkdir(t, root, "pictures")
	intoCache := filepath.Join(root, "into-cache")
	symlink(t, inCache, intoCache)
	linkedCache := filepath.Join(root, "linked-cache")
	symlink(t, cache, linkedCache)
	toPictures := filepath.Join(root, "to-pictures")
	symlink(t, pictures, toPictures)

	assert.ErrorContains(t, CheckFolder(intoCache, []string{cache}), "can be deleted")
	assert.ErrorContains(t, CheckFolder(inCache, []string{linkedCache}), "can be deleted")
	assert.ErrorContains(t, CheckFolder(inCache, []string{filepath.Join(linkedCache, "photos", "new")}), "contains")
	assert.NoError(t, CheckFolder(toPictures, []string{cache}))
}

func readOnlyDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder cannot be made read-only here")
	}
	dir := mkdir(t, t.TempDir(), "locked")
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	return dir
}

func TestCheckFolderReadOnly(t *testing.T) {
	dir := readOnlyDir(t)
	err := CheckFolder(dir, nil)
	assert.ErrorIs(t, err, fs.ErrPermission)
	assert.ErrorContains(t, err, dir[strings.LastIndex(dir, string(filepath.Separator))+1:])
}

func TestWriteError(t *testing.T) {
	const advice = "Controlled folder access"
	assert.ErrorContains(t, writeError("x", "windows", fs.ErrPermission), advice)
	assert.NotContains(t, writeError("x", "windows", fs.ErrNotExist).Error(), advice)
	assert.NotContains(t, writeError("x", "linux", fs.ErrPermission).Error(), advice)
}

func TestContains(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name          string
		parent, child string
		want          bool
	}{
		{"same", filepath.Join(root, "a"), filepath.Join(root, "a"), true},
		{"child", filepath.Join(root, "a"), filepath.Join(root, "a", "b", "c"), true},
		{"parent of parent", filepath.Join(root, "a", "b"), filepath.Join(root, "a"), false},
		{"same prefix", filepath.Join(root, "a", "b"), filepath.Join(root, "a", "bc"), false},
		{"name starting with dots", filepath.Join(root, "a"), filepath.Join(root, "a", "..b"), true},
		{"other case", filepath.Join(root, "Photos"), filepath.Join(root, "photos", "x"), foldsCase},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Contains(tt.parent, tt.child)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	_, err := Contains("a", root)
	assert.Error(t, err)
}

func TestSyncProvider(t *testing.T) {
	root := t.TempDir()
	names := []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"}
	for _, set := range names {
		t.Run(set, func(t *testing.T) {
			for _, name := range names {
				t.Setenv(name, "")
			}
			t.Setenv(set, filepath.Join(root, "OneDrive"))
			assert.Equal(t, "OneDrive", SyncProvider(filepath.Join(root, "OneDrive", "Pictures")))
			assert.Empty(t, SyncProvider(filepath.Join(root, "OneDrive - old")))
			assert.Empty(t, SyncProvider(root))
		})
	}
}

// The message is shown in Settings, so it must not name the test file.
func TestWriteErrorNamesOnlyTheFolder(t *testing.T) {
	cause := &fs.PathError{Op: "open", Path: "/photos/.cullsnap-write-test-123", Err: fs.ErrPermission}

	err := writeError("/photos", "darwin", cause)

	assert.ErrorIs(t, err, fs.ErrPermission)
	assert.EqualError(t, err, `cannot save files in "/photos": permission denied`)
}
