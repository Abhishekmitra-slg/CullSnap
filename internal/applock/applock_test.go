package applock

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEveryRunningAppCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", Name)
	held := func() bool {
		is, err := Held(path)
		require.NoError(t, err)
		return is
	}
	assert.False(t, held())

	first, err := Hold(path)
	require.NoError(t, err)
	second, err := Hold(path)
	require.NoError(t, err)
	assert.True(t, held())
	require.NoError(t, first())
	assert.True(t, held(), "the second still runs")
	require.NoError(t, second())
	assert.False(t, held())
}

func TestTakeWaitsForItsTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), OpeningName)
	release, err := Take(path, 0)
	require.NoError(t, err)
	_, err = Take(path, 50*time.Millisecond)
	require.ErrorIs(t, err, errBusy)

	done := make(chan error, 1)
	go func() {
		again, err := Take(path, 10*time.Second)
		if err == nil {
			err = again()
		}
		done <- err
	}()
	time.Sleep(30 * time.Millisecond)
	require.NoError(t, release())
	assert.NoError(t, <-done)
}
