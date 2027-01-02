package buildconfig

import (
	"cmp"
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
// records what "go run" was asked to do and what wails.json held then, and what
// "go build" was asked to make.
const fakeGo = `#!/bin/sh
if [ "$1" = "list" ]; then
  echo v2.0.0-test
  exit 0
fi
if [ "$1" = "build" ]; then
  echo "$GOOS/$GOARCH $*" > program.txt
  exit 0
fi
if [ "$1" = "env" ]; then
  echo amd64
  exit 0
fi
echo "$@" > ran.txt
cp wails.json seen.json
exit "${FAKE_GO_EXIT:-0}"
`

// fakeTool is a script that stands in for a command and ends with status.
func fakeTool(output, status string) []byte {
	return []byte("#!/bin/sh\necho " + output + "\nexit " + status + "\n")
}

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
		webKit41    bool   // WebKitGTK 4.1 is installed
		wantTags    string // what the script adds to the Wails command
		platform    string // passed with -platform
		uname       string // Linux if empty
		wantProgram string // the system the cullsnap command was built for
	}{
		{name: "release tag", version: "v1.2.3", command: "build", wantVersion: "1.2.3"},
		{name: "no v prefix", version: "1.2.3", command: "build", wantVersion: "1.2.3"},
		{name: "pre-release suffix is dropped", version: "v1.2.3-rc.1", command: "build", wantVersion: "1.2.3"},
		{name: "no version", command: "build", wantVersion: "0.0.0"},
		{name: "dev version", version: "dev", command: "build", wantVersion: "0.0.0"},
		{name: "other commands are not stamped", version: "v1.2.3", command: "dev", wantVersion: "0.0.0"},
		{name: "failed build still restores", version: "v1.2.3", command: "build", exitCode: "1", wantVersion: "1.2.3", wantErr: true},
		{name: "build with WebKitGTK 4.1", command: "build", webKit41: true, wantVersion: "0.0.0", wantTags: " -tags webkit2_41"},
		{name: "dev with WebKitGTK 4.1", command: "dev", webKit41: true, wantVersion: "0.0.0", wantTags: " -tags webkit2_41"},
		{
			name: "a Windows build carries the command", version: "v1.2.3", command: "build", platform: "windows/arm64",
			wantVersion: "1.2.3", wantProgram: "windows/arm64",
		},
		{name: "a build on Windows without -platform", command: "build", uname: "MINGW64_NT", wantVersion: "0.0.0", wantProgram: "windows/amd64"},
		{name: "other builds do not", command: "build", platform: "darwin/universal", wantVersion: "0.0.0"},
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
			// The machine that runs the test must not decide what the script adds.
			pkgConfig := "1"
			if tt.webKit41 {
				pkgConfig = "0"
			}
			require.NoError(t, os.WriteFile(filepath.Join(bin, "uname"), fakeTool(cmp.Or(tt.uname, "Linux"), "0"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(bin, "pkg-config"), fakeTool("", pkgConfig), 0o755))

			args := []string{filepath.Join(root, "scripts", "wails.sh"), tt.command}
			if tt.platform != "" {
				args = append(args, "-platform", tt.platform)
			}
			cmd := exec.Command("bash", args...)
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
			passed := tt.command
			if tt.platform != "" {
				passed += " -platform " + tt.platform
			}
			assert.Equal(t, "run github.com/wailsapp/wails/v2/cmd/wails@v2.0.0-test "+passed+tt.wantTags+"\n", string(ran))

			if tt.wantProgram == "" {
				assert.NoFileExists(t, filepath.Join(root, "program.txt"))
			} else {
				program, err := os.ReadFile(filepath.Join(root, "program.txt"))
				require.NoError(t, err)
				assert.Contains(t, string(program), tt.wantProgram+" build ")
				assert.Contains(t, string(program), "-X main.version="+tt.version)
				assert.Contains(t, string(program), "./tools/cullsnap-pipe")
			}

			seen, err := os.ReadFile(filepath.Join(root, "seen.json"))
			require.NoError(t, err)
			assert.Contains(t, string(seen), `"productVersion": "`+tt.wantVersion+`"`)
		})
	}
}
