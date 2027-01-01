package work_test

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/work"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestZeroValue(t *testing.T) {
	var h work.Host
	require.NoError(t, h.WaitStarted())
	require.NoError(t, h.Context().Err())
	h.Emit("nowhere")
	h.Cancel()
	assert.True(t, h.AwaitStart(context.Background()))
}

func TestHoldUntilStarted(t *testing.T) {
	for name, failure := range map[string]error{"started": nil, "failed": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			var h work.Host
			h.Hold()
			ended, cancel := context.WithCancel(context.Background())
			cancel()
			assert.False(t, h.AwaitStart(ended))

			began := make(chan error)
			go func() {
				_, end, err := h.Begin("early")
				if err == nil {
					end(&err)
				}
				began <- err
			}()
			select {
			case <-began:
				t.Fatal("work began before startup was over")
			case <-time.After(20 * time.Millisecond):
			}
			h.Started(failure)
			if failure == nil {
				require.NoError(t, <-began)
			} else {
				require.ErrorIs(t, <-began, work.ErrStartupFailed)
			}
		})
	}
}

func TestPanicsBecomeErrors(t *testing.T) {
	var h work.Host
	called := func() (err error) {
		_, end, err := h.Begin("breaking")
		if err != nil {
			return err
		}
		defer end(&err)
		panic("broken")
	}()
	require.ErrorContains(t, called, "breaking")

	panicked := make(chan error, 1)
	require.True(t, h.Go("breaking in the background", func(context.Context) { panic("broken") },
		func(err error) { panicked <- err }))
	require.Error(t, <-panicked)
}

func TestCloseCancelWait(t *testing.T) {
	var h work.Host
	var sent []string
	h.Start(context.Background(), func(name string, _ ...any) { sent = append(sent, name) })
	h.Emit("before")

	require.True(t, h.Go("waiting", func(ctx context.Context) { <-ctx.Done() }, nil))
	h.Close()
	assert.False(t, h.Go("late", func(context.Context) {}, nil))
	_, _, err := h.Begin("late")
	require.ErrorIs(t, err, work.ErrShuttingDown)

	short, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	assert.False(t, h.Wait(short), "work still runs")
	h.Cancel()
	long, stopLong := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopLong()
	assert.True(t, h.Wait(long))
	h.Emit("after")
	assert.Equal(t, []string{"before"}, sent)
}
