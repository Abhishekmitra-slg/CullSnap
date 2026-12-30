package updater

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeApp creates an app bundle and returns the path of its program.
func makeApp(t *testing.T, bundle string) string {
	t.Helper()
	exe := filepath.Join(bundle, "Contents", "MacOS", "CullSnap")
	require.NoError(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	require.NoError(t, os.WriteFile(exe, []byte("program"), 0o755))
	return exe
}

// recordCask adds the Caskroom entry that Homebrew leaves: a link to the app.
func recordCask(t *testing.T, prefix, version, bundle string) {
	t.Helper()
	dir := filepath.Join(prefix, "Caskroom", "cullsnap", version)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.Symlink(bundle, filepath.Join(dir, "CullSnap.app")))
}

func TestIsCaskInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("casks exist only on macOS, and links need extra rights on Windows")
	}

	// Each case gets an empty disk with both prefixes and returns the program to check.
	tests := []struct {
		name  string
		setup func(t *testing.T, root, appleSilicon, intel string) string
		want  bool
	}{
		{
			name: "cask on Apple silicon, moved to Applications",
			setup: func(t *testing.T, root, appleSilicon, _ string) string {
				app := filepath.Join(root, "Applications", "CullSnap.app")
				exe := makeApp(t, app)
				recordCask(t, appleSilicon, "2.0.0", app)
				return exe
			},
			want: true,
		},
		{
			name: "cask on Intel, moved to Applications",
			setup: func(t *testing.T, root, _, intel string) string {
				app := filepath.Join(root, "Applications", "CullSnap.app")
				exe := makeApp(t, app)
				recordCask(t, intel, "2.0.0", app)
				return exe
			},
			want: true,
		},
		{
			name: "app left inside the Caskroom",
			setup: func(t *testing.T, _, appleSilicon, _ string) string {
				return makeApp(t, filepath.Join(appleSilicon, "Caskroom", "cullsnap", "2.0.0", "CullSnap.app"))
			},
			want: true,
		},
		{
			name: "manual install on a Mac with Homebrew",
			setup: func(t *testing.T, root, appleSilicon, _ string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(appleSilicon, "Caskroom"), 0o755))
				return makeApp(t, filepath.Join(root, "Applications", "CullSnap.app"))
			},
		},
		{
			name: "downloaded copy next to a cask install",
			setup: func(t *testing.T, root, appleSilicon, _ string) string {
				installed := filepath.Join(root, "Applications", "CullSnap.app")
				makeApp(t, installed)
				recordCask(t, appleSilicon, "2.0.0", installed)
				return makeApp(t, filepath.Join(root, "Downloads", "CullSnap.app"))
			},
		},
		{
			name: "link left behind by a removed cask",
			setup: func(t *testing.T, root, appleSilicon, _ string) string {
				recordCask(t, appleSilicon, "2.0.0", filepath.Join(root, "gone", "CullSnap.app"))
				return makeApp(t, filepath.Join(root, "Applications", "CullSnap.app"))
			},
		},
		{
			name: "no Homebrew",
			setup: func(t *testing.T, root, _, _ string) string {
				return makeApp(t, filepath.Join(root, "Applications", "CullSnap.app"))
			},
		},
		{
			name: "folder that is only named homebrew",
			setup: func(t *testing.T, root, _, _ string) string {
				return makeApp(t, filepath.Join(root, "homebrew", "CullSnap.app"))
			},
		},
		{
			name: "program outside an app bundle",
			setup: func(t *testing.T, root, _, _ string) string {
				return filepath.Join(root, "bin", "CullSnap")
			},
		},
		{
			name: "bundle that no longer exists",
			setup: func(_ *testing.T, root, _, _ string) string {
				return filepath.Join(root, "CullSnap.app", "Contents", "MacOS", "CullSnap")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			appleSilicon := filepath.Join(root, "opt", "homebrew")
			intel := filepath.Join(root, "usr", "local")
			exe := tt.setup(t, root, appleSilicon, intel)
			assert.Equal(t, tt.want, isCaskInstall(exe, []string{appleSilicon, intel}))
		})
	}
}

func TestHomebrewPrefixes(t *testing.T) {
	t.Setenv("HOMEBREW_PREFIX", "")
	assert.Equal(t, []string{"/opt/homebrew", "/usr/local"}, homebrewPrefixes())

	t.Setenv("HOMEBREW_PREFIX", "/custom/brew")
	assert.Contains(t, homebrewPrefixes(), "/custom/brew")
}

// TestRealCaskInstall checks an app that Homebrew itself installed. CI installs
// one; see "Check that a Homebrew install is recognized" in ci.yml.
func TestRealCaskInstall(t *testing.T) {
	app := os.Getenv("CULLSNAP_TEST_CASK_APP")
	if app == "" {
		t.Skip("needs a cask installed by CI")
	}
	exe, err := filepath.EvalSymlinks(filepath.Join(app, "Contents", "MacOS", "CullSnap"))
	require.NoError(t, err)
	t.Logf("Homebrew installed the program at %s", exe)
	assert.True(t, isCaskInstall(exe, homebrewPrefixes()), "the installed app must count as Homebrew's")

	// The same app copied by hand is not Homebrew's.
	copied := filepath.Join(t.TempDir(), "CullSnap.app")
	require.NoError(t, os.CopyFS(copied, os.DirFS(app)))
	assert.False(t, isCaskInstall(filepath.Join(copied, "Contents", "MacOS", "CullSnap"), homebrewPrefixes()))
}
