package buildconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const projectFile = `{
  "info": {
    "productVersion": "0.0.0"
  }
}
`

// fakeGo stands in for the go command: it reports a Wails version for "go list"
// and records what "go run" was asked to do and what wails.json held then.
const fakeGo = `#!/bin/sh
if [ "$1" = "list" ]; then
  echo v2.0.0-test
  exit 0
fi
echo "$@" > ran.txt
cp wails.json seen.json
exit "${FAKE_GO_EXIT:-0}"
`

func TestWailsScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash on Windows runners may be WSL; CI runs the script itself there")
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "wails.sh"))
	require.NoError(t, err)

	tests := []struct {
		name        string
		version     string
		command     string
		exitCode    string
		wantVersion string // productVersion while Wails ran
		wantErr     bool
		wantNoRun   bool
	}{
		{name: "release tag", version: "v1.2.3", command: "build", wantVersion: "1.2.3"},
		{name: "no v prefix", version: "1.2.3", command: "build", wantVersion: "1.2.3"},
		{name: "pre-release suffix is dropped", version: "v1.2.3-rc.1", command: "build", wantVersion: "1.2.3"},
		{name: "no version", command: "build", wantVersion: "0.0.0"},
		{name: "dev version", version: "dev", command: "build", wantVersion: "0.0.0"},
		{name: "other commands are not stamped", version: "v1.2.3", command: "dev", wantVersion: "0.0.0"},
		{name: "failed build still restores", version: "v1.2.3", command: "build", exitCode: "1", wantVersion: "1.2.3", wantErr: true},
		{name: "malformed version", version: "v1.2", command: "build", wantErr: true, wantNoRun: true},
		{name: "version with sed characters", version: "v1.2.3/e", command: "build", wantErr: true, wantNoRun: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			bin := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(root, "scripts"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "wails.sh"), script, 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "wails.json"), []byte(projectFile), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(bin, "go"), []byte(fakeGo), 0o755))

			cmd := exec.Command("bash", filepath.Join(root, "scripts", "wails.sh"), tt.command)
			cmd.Env = append(os.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"VERSION="+tt.version,
				"FAKE_GO_EXIT="+tt.exitCode,
			)
			out, err := cmd.CombinedOutput()
			if tt.wantErr {
				require.Error(t, err, string(out))
			} else {
				require.NoError(t, err, string(out))
			}

			after, err := os.ReadFile(filepath.Join(root, "wails.json"))
			require.NoError(t, err)
			assert.Equal(t, projectFile, string(after), "wails.json must be left as it was")

			if tt.wantNoRun {
				assert.NoFileExists(t, filepath.Join(root, "ran.txt"))
				return
			}
			ran, err := os.ReadFile(filepath.Join(root, "ran.txt"))
			require.NoError(t, err)
			assert.Equal(t, "run github.com/wailsapp/wails/v2/cmd/wails@v2.0.0-test "+tt.command+"\n", string(ran))

			seen, err := os.ReadFile(filepath.Join(root, "seen.json"))
			require.NoError(t, err)
			assert.Contains(t, string(seen), `"productVersion": "`+tt.wantVersion+`"`)
		})
	}
}
