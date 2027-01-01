package photofiles_test

import (
	"context"
	"cullsnap/internal/photofiles"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOneRunAtATime(t *testing.T) {
	var l photofiles.Locks
	l.CancelRun() // nothing runs

	ctx, finish, err := l.StartRun(context.Background())
	require.NoError(t, err)
	_, _, err = l.StartRun(context.Background())
	require.ErrorIs(t, err, photofiles.ErrRunning)
	_, ok := l.TryPause()
	assert.False(t, ok)

	l.CancelRun()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	finish()

	resume, ok := l.TryPause()
	require.True(t, ok)
	_, _, err = l.StartRun(context.Background())
	require.ErrorIs(t, err, photofiles.ErrRunning)
	resume()
	_, finish, err = l.StartRun(context.Background())
	require.NoError(t, err)
	finish()
}

func TestLockGivesUp(t *testing.T) {
	var l photofiles.Locks
	l.Files.Lock()
	assert.False(t, l.Files.TryLock())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, l.Files.LockContext(ctx), context.DeadlineExceeded)
	l.Files.Unlock()
	require.ErrorIs(t, l.Files.LockContext(ctx), context.DeadlineExceeded, "an ended context takes no lock")
	require.NoError(t, l.Files.LockContext(context.Background()))
	l.Files.Unlock()
}
