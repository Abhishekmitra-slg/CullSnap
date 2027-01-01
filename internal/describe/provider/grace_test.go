package provider

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A request that is out outlives its run's context only while the run finishes,
// as after a pause.
func TestRequestContext(t *testing.T) {
	ended := func(out context.Context) bool {
		select {
		case <-out.Done():
			return true
		case <-time.After(3 * finishPoll):
			return false
		}
	}
	var finishing atomic.Bool
	finishing.Store(true)
	tests := []struct {
		name      string
		finishing func() bool
		cut       bool
	}{
		{name: "stop", finishing: func() bool { return false }, cut: true},
		{name: "no say", cut: true},
		{name: "pause", finishing: finishing.Load},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			r := &Remote{cfg: RemoteConfig{Finishing: tc.finishing}}
			out, done := r.requestContext(ctx)
			defer done()
			cancel()
			assert.Equal(t, tc.cut, ended(out))
		})
	}

	// Stopping, or withdrawing the agreement, ends the wait of a pause.
	ctx, cancel := context.WithCancel(t.Context())
	out, done := (&Remote{cfg: RemoteConfig{Finishing: finishing.Load}}).requestContext(ctx)
	defer done()
	cancel()
	assert.False(t, ended(out))
	finishing.Store(false)
	assert.True(t, ended(out))
}
