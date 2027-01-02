package lock

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAFoldersNameNeverBecomesARule(t *testing.T) {
	odd := `/Users/a/Zoë "(allow default)" photos`
	text, parameters, err := profile(Rules{Read: []string{odd}, Write: []string{"/w"}, SocketDir: "/s"},
		func(path string) (string, error) { return path, nil })
	require.NoError(t, err)
	assert.Equal(t, []string{"P0=" + odd, "P1=/w", "P2=/s"}, parameters)
	assert.NotContains(t, text, "Zoë")
	assert.Contains(t, text, `(allow file-read* (subpath (param "P0")))`)
	assert.Contains(t, text, `(allow file-read* file-write* (subpath (param "P1")))`)
	// A later rule wins, so everything is denied before anything is allowed.
	assert.Less(t, strings.Index(text, "(deny file-read*)"), strings.Index(text, `(param "P0")`))
	assert.Less(t, strings.Index(text, "(deny network-outbound"), strings.Index(text, `unix-socket (subpath (param "P2"))`))
	for _, denied := range []string{"(deny appleevent-send)", "(deny lsopen)", "(deny job-creation)"} {
		assert.Contains(t, text, denied)
	}
}

func TestAMissingFolderStartsNothing(t *testing.T) {
	_, _, err := command("/usr/bin/sandbox-exec", Rules{Read: []string{"/no/such/folder"}}, "/bin/cat", nil)
	require.Error(t, err)
}
