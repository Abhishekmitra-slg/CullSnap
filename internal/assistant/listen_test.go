package assistant

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/lock"
	"io"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A locked program on Linux can use no socket of a file, so it would be left
// without tools on one.
func TestTheToolsComeWhereTheProgramCanReachThem(t *testing.T) {
	handler := func(context.Context, io.ReadWriteCloser) {}
	where := func(launch agent.Launch) string {
		listener, err := listen(t.TempDir(), launch, handler)
		require.NoError(t, err)
		defer func() { assert.NoError(t, listener.Close()) }()
		return listener.Spec("cullsnap").Env[0].Value
	}

	assert.True(t, filepath.IsAbs(where(agent.Launch{})))
	locked := where(agent.Launch{Lock: &lock.Rules{}})
	if lock.NoLocalSockets {
		assert.Regexp(t, `^127\.0\.0\.1:\d+$`, locked)
	} else {
		assert.True(t, filepath.IsAbs(locked))
	}
}
