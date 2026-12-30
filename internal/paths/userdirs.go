package paths

import (
	"path"
	"path/filepath"
	"strings"
)

// parseUserDirs returns the folder that the content of a user-dirs.dirs file sets
// for key. A line has the form KEY="$HOME/sub" or KEY="/absolute", with backslash
// escapes inside the quotes. Other lines, including comments, are ignored, and the
// last valid line wins.
func parseUserDirs(content, key, home string) (dir string, found bool) {
	for line := range strings.Lines(content) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), key)
		if !ok {
			continue
		}
		rest, ok = strings.CutPrefix(strings.TrimSpace(rest), "=")
		if !ok {
			continue
		}
		rest, ok = strings.CutPrefix(strings.TrimSpace(rest), `"`)
		if !ok {
			continue
		}

		// $HOME only counts when written plainly, so look before unescaping.
		rest, underHome := strings.CutPrefix(rest, "$HOME")
		if underHome && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, `"`) {
			continue
		}

		value, ok := unquote(rest)
		switch {
		case !ok:
		case underHome:
			dir, found = filepath.Join(home, value), true
		case path.IsAbs(value):
			dir, found = filepath.Clean(value), true
		}
	}
	return dir, found
}

// unquote reads up to the closing quote and removes backslash escapes. It reports
// false if there is no closing quote.
func unquote(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			return b.String(), true
		case '\\':
			if i++; i == len(s) {
				return "", false
			}
		}
		b.WriteByte(s[i])
	}
	return "", false
}
