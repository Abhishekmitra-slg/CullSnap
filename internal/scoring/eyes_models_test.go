package scoring

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The models in the app must be the ones that the pinned hashes name.
func TestInstallEyeModels(t *testing.T) {
	mm, err := NewModelManager(t.TempDir())
	require.NoError(t, err)
	mm.RegisterAll(eyeModels())

	require.NoError(t, installEyeModels(mm))
	for _, spec := range eyeModels() {
		path, err := mm.VerifiedPath(spec.Name)
		require.NoError(t, err)
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, spec.Size, info.Size(), spec.Name)
	}

	// A damaged file is replaced.
	require.NoError(t, os.WriteFile(mm.ModelPath(meshModelName), []byte("cut off"), 0o600))
	require.NoError(t, installEyeModels(mm))
	_, err = mm.VerifiedPath(meshModelName)
	assert.NoError(t, err)
}
