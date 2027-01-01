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
	write(t, filepath.Join(root, "lib", "node_modules", "codex-acp", "package.json"), `{"name":"codex-acp","version":"2.18.0"}`)
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	for _, dir := range []string{one, two} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.Symlink(script, filepath.Join(dir, "codex-acp")))
	}

	found := Search([]string{one, two, filepath.Join(root, "none")}, []string{"codex-acp"}, "codex-acp")
	require.Len(t, found, 1)
	real, err := filepath.EvalSymlinks(script)
	require.NoError(t, err)
	assert.Equal(t, real, found[0].Path)
	assert.Equal(t, "2.18.0", found[0].Version)
	assert.Positive(t, found[0].Size)
}

func TestVersionIsOfTheProgramsOwnPackage(t *testing.T) {
	root := t.TempDir()
	program := filepath.Join(root, "pkg", "dist", "index.js")
	write(t, program, "x")
	// Of something else: the person's own project, and a file that only says
	// how to load the scripts.
	write(t, filepath.Join(root, "package.json"), `{"name":"mine","version":"1.0.0"}`)
	write(t, filepath.Join(root, "pkg", "dist", "package.json"), `{"type":"module"}`)
	assert.Empty(t, Version(program, "@maker/agent"))
	write(t, filepath.Join(root, "pkg", "package.json"), `{"name":"@maker/agent","version":"3.1.0"}`)
	assert.Equal(t, "3.1.0", Version(program, "@maker/agent"))
	assert.Empty(t, Version(program, ""))

	shim := filepath.Join(root, "npm", "agent.cmd")
	write(t, filepath.Join(root, "npm", "node_modules", "@maker", "agent", "package.json"),
		`{"name":"@maker/agent","version":"4.0.0"}`)
	assert.Equal(t, "4.0.0", Version(shim, "@maker/agent"))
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
	assert.NotContains(t, places, filepath.Join(home, ".volta", "bin"))
	assert.Contains(t, places, filepath.Join(home, ".nvm", "versions", "node", "v22.10.1", "bin"))
}

func TestCompare(t *testing.T) {
	assert.Negative(t, Compare("2.9.0", "2.18.0"))
	assert.Positive(t, Compare("v3.0.0", "2.18.0"))
	assert.Zero(t, Compare("2.18.0", "2.18.0-beta.1"))
}
