package paths

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseUserDirs(t *testing.T) {
	home := t.TempDir()
	under := func(parts ...string) string { return filepath.Join(append([]string{home}, parts...)...) }
	absolute := filepath.FromSlash("/mnt/photos")

	tests := []struct {
		name    string
		content string
		want    string // empty means not found
	}{
		{"under home", `XDG_PICTURES_DIR="$HOME/Bilder"`, under("Bilder")},
		{"absolute", `XDG_PICTURES_DIR="/mnt/photos"`, absolute},
		{"spaces", `  XDG_PICTURES_DIR = "$HOME/My Pictures"  `, under("My Pictures")},
		{"CRLF", "XDG_PICTURES_DIR=\"$HOME/Bilder\"\r\n", under("Bilder")},
		{"among comments and other keys", "# XDG_PICTURES_DIR=\"/no\"\nXDG_MUSIC_DIR=\"$HOME/Music\"\nXDG_PICTURES_DIR=\"$HOME/Bilder\"\n", under("Bilder")},
		{"text after the closing quote", `XDG_PICTURES_DIR="$HOME/Bilder" # mine`, under("Bilder")},
		{"escaped quote and backslash", `XDG_PICTURES_DIR="$HOME/a\"b\\c"`, under(`a"b\c`)},
		{"escaped dollar", `XDG_PICTURES_DIR="$HOME/\$x"`, under("$x")},
		{"last line wins", "XDG_PICTURES_DIR=\"$HOME/a\"\nXDG_PICTURES_DIR=\"$HOME/b\"", under("b")},
		{"later garbage is ignored", "XDG_PICTURES_DIR=\"$HOME/a\"\nXDG_PICTURES_DIR=b", under("a")},
		{"home itself", `XDG_PICTURES_DIR="$HOME"`, filepath.Clean(home)},
		{"home with slash", `XDG_PICTURES_DIR="$HOME/"`, filepath.Clean(home)},
		{"relative", `XDG_PICTURES_DIR="Pictures"`, ""},
		{"other variable", `XDG_PICTURES_DIR="$HOMEDIR/Pictures"`, ""},
		{"escaped HOME", `XDG_PICTURES_DIR="\$HOME/Pictures"`, ""},
		{"no quotes", `XDG_PICTURES_DIR=/mnt/photos`, ""},
		{"single quotes", `XDG_PICTURES_DIR='/mnt/photos'`, ""},
		{"no closing quote", `XDG_PICTURES_DIR="/mnt/photos`, ""},
		{"trailing backslash", `XDG_PICTURES_DIR="/mnt\`, ""},
		{"longer name", `XDG_PICTURES_DIR_OLD="/mnt/photos"`, ""},
		{"commented out", `#XDG_PICTURES_DIR="/mnt/photos"`, ""},
		{"garbage", "\x00\x01 = \" \n===", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseUserDirs(tt.content, "XDG_PICTURES_DIR", home)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want != "", ok)
		})
	}
}
