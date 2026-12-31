package proc

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	// batchPunctuation holds the characters besides letters and digits that cmd.exe
	// takes as they are inside quotes.
	batchPunctuation = `_ .\/:=@,+-`
	// batchPathPunctuation is accepted in the batch file's own path as well. These
	// mean nothing inside quotes, where npm's shims keep their folder, and they
	// are common there: "Program Files (x86)", O'Brien, and short names with ~.
	batchPathPunctuation = batchPunctuation + `()'~`
)

// batchCommandLine builds the command line that runs a batch file. cmd.exe reads
// the file's path and arguments as script text, where characters such as & and %
// run other programs or insert variables, so anything unusual is refused.
func batchCommandLine(path string, args []string) (string, error) {
	quoted := make([]string, 0, len(args)+1)
	if bad, ok := unsafeForBatch(path, batchPathPunctuation); ok {
		return "", fmt.Errorf("can't safely start %s on Windows: its path holds the character %q. "+
			"Install it in a folder without that character", filepath.Base(path), bad)
	}
	for i, arg := range append([]string{path}, args...) {
		if bad, ok := unsafeForBatch(arg, batchPunctuation); ok && i > 0 {
			return "", fmt.Errorf("can't safely pass the character %q to %s on Windows", bad, filepath.Base(path))
		}
		// A backslash before the closing quote would make the program that the
		// batch file starts read the quote as a letter, so those are doubled.
		trailing := len(arg) - len(strings.TrimRight(arg, `\`))
		quoted = append(quoted, `"`+arg+strings.Repeat(`\`, trailing)+`"`)
	}
	// /d skips commands that the registry would run first, /v:off keeps ! a
	// letter, and /s removes exactly the outer pair of quotes.
	return `cmd.exe /d /v:off /s /c "` + strings.Join(quoted, " ") + `"`, nil
}

func unsafeForBatch(value, punctuation string) (rune, bool) {
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(punctuation, r) {
			return r, true
		}
	}
	return 0, false
}
