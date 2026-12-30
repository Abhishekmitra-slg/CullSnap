//go:build !windows && !darwin

package paths

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPicturesDir(t *testing.T) {
	tests := []struct {
		name       string
		env        string // XDG_PICTURES_DIR, with ~ for the home folder
		file       string // user-dirs.dirs, not written when empty
		configHome bool   // put the file below XDG_CONFIG_HOME
		want       string // below home
	}{
		{name: "nothing set", want: "Pictures"},
		{name: "env", env: "~/env", file: `XDG_PICTURES_DIR="$HOME/file"`, want: "env"},
		{name: "relative env", env: "env", file: `XDG_PICTURES_DIR="$HOME/file"`, want: "file"},
		{name: "env is home", env: "~", file: `XDG_PICTURES_DIR="$HOME/file"`, want: "Pictures"},
		{name: "file", file: `XDG_PICTURES_DIR="$HOME/file"`, want: "file"},
		{name: "file below XDG_CONFIG_HOME", file: `XDG_PICTURES_DIR="$HOME/file"`, configHome: true, want: "file"},
		{name: "turned off", file: `XDG_PICTURES_DIR="$HOME/"`, want: "Pictures"},
		{name: "garbage", file: "garbage", want: "Pictures"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			env := tt.env
			if env != "" && env[0] == '~' {
				env = filepath.Join(home, env[1:])
			}
			configDir := filepath.Join(home, ".config")
			t.Setenv("XDG_CONFIG_HOME", "")
			if tt.configHome {
				configDir = t.TempDir()
				t.Setenv("XDG_CONFIG_HOME", configDir)
			}
			t.Setenv("XDG_PICTURES_DIR", env)
			if tt.file != "" {
				require.NoError(t, os.MkdirAll(configDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(configDir, "user-dirs.dirs"), []byte(tt.file), 0o600))
			}
			assert.Equal(t, filepath.Join(home, tt.want), picturesDir(home))
		})
	}
}
