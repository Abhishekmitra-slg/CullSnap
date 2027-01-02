//go:build windows

package install

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

// A key of the test's own: the real Path of the computer is not touched.
func TestThePathKeepsItsKindAndEveryByte(t *testing.T) {
	const key = `Software\CullSnapTest-install`
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, key) })
	told := 0
	path := registryPath{key: key, changed: func() { told++ }}

	value, expand, err := path.Read()
	require.NoError(t, err)
	assert.Empty(t, value)
	assert.True(t, expand)

	for _, expand := range []bool{true, false} {
		const want = `%USERPROFILE%\tools;;C:\Program Files\Ünï\;`
		require.NoError(t, path.Write(want, expand))
		value, got, err := path.Read()
		require.NoError(t, err)
		assert.Equal(t, want, value)
		assert.Equal(t, expand, got)
	}
	assert.Equal(t, 2, told)
}
