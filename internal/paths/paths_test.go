package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHome points every variable that Resolve reads at a new folder.
func fakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv(DataDirEnv, "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "Roaming"))
	t.Setenv("LocalAppData", filepath.Join(home, "Local"))
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_PICTURES_DIR", "")
	return home
}

func items(l Layout) map[string]string {
	return map[string]string{
		"Database":       l.Database(),
		"Tokens":         l.Tokens(),
		"Previews":       l.Previews(),
		"Log":            l.Log(),
		"Thumbs":         l.Thumbs(),
		"ImportStaging":  l.ImportStaging(),
		"DefaultImports": l.DefaultImports(),
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "Resolve must not create anything")
}

func TestResolveOverride(t *testing.T) {
	home := fakeHome(t)
	dir := t.TempDir()
	t.Setenv(DataDirEnv, dir)

	l, err := Resolve()
	require.NoError(t, err)

	assert.Equal(t, Layout{
		Config:   filepath.Join(dir, "config"),
		Cache:    filepath.Join(dir, "cache"),
		Runtime:  filepath.Join(dir, "runtime"),
		Pictures: filepath.Join(dir, "Pictures"),
	}, l)
	want := map[string]string{
		"Database":       "config/cullsnap.db",
		"Log":            "config/cullsnap.log",
		"Tokens":         "config/tokens",
		"Thumbs":         "cache/thumbs",
		"Previews":       "cache/previews",
		"ImportStaging":  "cache/import-staging",
		"DefaultImports": "Pictures/CullSnap Imports",
	}
	assert.Equal(t, filepath.Join(dir, "runtime", "previews"), l.EarlierPreviews())
	for name, got := range items(l) {
		assert.Equal(t, filepath.Join(dir, filepath.FromSlash(want[name])), got, name)
		assert.True(t, strings.HasPrefix(got, dir+string(filepath.Separator)), name)
	}
	assertEmptyDir(t, dir)
	assertEmptyDir(t, home)
}

func TestResolveOverrideMustBeAbsolute(t *testing.T) {
	for _, value := range []string{"data", ".", "..", filepath.Join("a", "b"), "~"} {
		t.Run(value, func(t *testing.T) {
			fakeHome(t)
			t.Setenv(DataDirEnv, value)
			_, err := Resolve()
			assert.ErrorContains(t, err, DataDirEnv)
		})
	}
}

// The defaults must stay where earlier versions put the data.
func TestResolveDefaults(t *testing.T) {
	home := fakeHome(t)
	config, err := os.UserConfigDir()
	require.NoError(t, err)
	cache, err := os.UserCacheDir()
	require.NoError(t, err)

	l, err := Resolve()
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(config, "CullSnap", "cullsnap.db"), l.Database())
	assert.Equal(t, filepath.Join(config, "CullSnap", "cullsnap.log"), l.Log())
	assert.Equal(t, filepath.Join(cache, "CullSnap", "thumbs"), l.Thumbs())
	assert.Equal(t, filepath.Join(home, ".cullsnap"), l.Runtime)
	assert.Equal(t, filepath.Join(config, "CullSnap", "tokens"), l.Tokens())
	assert.Equal(t, filepath.Join(cache, "CullSnap", "previews"), l.Previews())
	assert.Equal(t, filepath.Join(home, ".cullsnap", "previews"), l.EarlierPreviews())
	got, err := Home()
	require.NoError(t, err)
	assert.Equal(t, home, got)
	if runtime.GOOS == "windows" {
		// Windows reports the real known folder whatever the environment says.
		assert.True(t, filepath.IsAbs(l.Pictures), l.Pictures)
	} else {
		assert.Equal(t, filepath.Join(home, "Pictures"), l.Pictures)
	}
	assertEmptyDir(t, home)
}

func TestResolveWithoutCacheDir(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the cache folder only depends on HOME")
	}
	home := fakeHome(t)
	t.Setenv("XDG_CACHE_HOME", "relative")
	t.Setenv("LocalAppData", "")

	l, err := Resolve()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".cullsnap", "cache"), l.Cache)
}

func TestResolveErrors(t *testing.T) {
	tests := []struct {
		name  string
		unset []string
	}{
		{"no home", []string{"HOME", "USERPROFILE"}},
		{"no config folder", []string{"HOME", "AppData"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeHome(t)
			for _, key := range tt.unset {
				t.Setenv(key, "")
			}
			_, err := Resolve()
			assert.Error(t, err)
		})
	}
}
