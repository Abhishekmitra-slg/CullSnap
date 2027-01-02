package paths

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheCommandFollowsARedirectedDataFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(DataDirEnv, dir)
	place, err := Command()
	require.NoError(t, err)
	assert.Equal(t, CommandPlace{Dir: filepath.Join(dir, "bin"), Redirected: true}, place)

	t.Setenv(DataDirEnv, "")
	t.Setenv("HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	place, err = Command()
	require.NoError(t, err)
	assert.False(t, place.Redirected)
	assert.Contains(t, place.Dir, dir)
}
