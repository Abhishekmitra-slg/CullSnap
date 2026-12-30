package app

import (
	"cullsnap/internal/paths"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetAIStorageInfo_DatabaseSize(t *testing.T) {
	t.Setenv(paths.DataDirEnv, t.TempDir())
	layout, err := paths.Resolve()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(layout.Config, 0o700))
	require.NoError(t, os.WriteFile(layout.Database(), make([]byte, 3<<20), 0o600))

	a := newVLMTestApp(t)
	a.Paths = layout
	assert.Equal(t, int64(3), a.GetAIStorageInfo().ScoresDBSizeMB)
}
