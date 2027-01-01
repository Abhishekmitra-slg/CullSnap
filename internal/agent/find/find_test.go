package find

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
}

func TestSearchFindsEachProgramOnceWithItsVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("npm links its programs on macOS and Linux")
	}
	root := t.TempDir()
	script := filepath.Join(root, "lib", "node_modules", "codex-acp", "dist", "index.js")
	write(t, script, "#!/usr/bin/env node")
	write(t, filepath.Join(root, "lib", "node_modules", "codex-acp", "package.json"), `{"version":"2.18.0"}`)
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	for _, dir := range []string{one, two} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.Symlink(script, filepath.Join(dir, "codex-acp")))
	}

	found := Search([]string{one, two, filepath.Join(root, "none")}, []string{"codex-acp"}, "")
	require.Len(t, found, 1)
	real, err := filepath.EvalSymlinks(script)
	require.NoError(t, err)
	assert.Equal(t, real, found[0].Path)
	assert.Equal(t, "2.18.0", found[0].Version)
	assert.Positive(t, found[0].Size)
}

func TestCheckRefusesWhatOthersCanChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps this in access lists")
	}
	tests := map[string]func(t *testing.T, dir, program string){
		"writable file":   func(t *testing.T, _, program string) { require.NoError(t, os.Chmod(program, 0o757)) },
		"writable folder": func(t *testing.T, dir, _ string) { require.NoError(t, os.Chmod(dir, 0o777)) },
		"writable folder above": func(t *testing.T, dir, _ string) {
			require.NoError(t, os.Chmod(filepath.Dir(dir), 0o777))
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "above", "bin")
			program := filepath.Join(dir, "agent")
			write(t, program, "x")
			_, err := Check(program)
			require.NoError(t, err)
			change(t, dir, program)
			_, err = Check(program)
			assert.ErrorIs(t, err, ErrUnsafe)
		})
	}
	_, err := Check(t.TempDir())
	assert.Error(t, err, "a folder is no program")
}

func TestPlacesKeepsWholePathsOnce(t *testing.T) {
	home := t.TempDir()
	for _, version := range []string{"v9.0.0", "v22.4.0", "v22.10.1"} {
		require.NoError(t, os.MkdirAll(filepath.Join(home, ".nvm", "versions", "node", version), 0o755))
	}
	a := filepath.Join(home, "a")
	list := a + string(os.PathListSeparator) + "relative" + string(os.PathListSeparator) + a
	places := Places(home, list, a)
	assert.Equal(t, a, places[0])
	assert.NotContains(t, places, "relative")
	assert.NotContains(t, places[1:], a)
	assert.Contains(t, places, filepath.Join(home, ".nvm", "versions", "node", "v22.10.1", "bin"))
}

func TestCompare(t *testing.T) {
	assert.Negative(t, Compare("2.9.0", "2.18.0"))
	assert.Positive(t, Compare("v3.0.0", "2.18.0"))
	assert.Zero(t, Compare("2.18.0", "2.18.0-beta.1"))
}
