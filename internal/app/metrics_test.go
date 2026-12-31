package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMetricsAreOnlyWantedWhileTheWindowAsks(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name    string
		run     int
		stopped bool
		silence time.Duration
		want    bool
	}{
		{name: "asked just now", run: 2, want: true},
		{name: "silent for less than the patience", run: 2, silence: metricsPatience, want: true},
		{name: "silent too long", run: 2, silence: metricsPatience + time.Second},
		{name: "stopped by the window", run: 2, stopped: true},
		{name: "replaced by a newer sender", run: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cancelled := false
			w := &metricsWatch{run: 2, lastSeen: now.Add(-test.silence), stop: func() { cancelled = true }}
			if test.stopped {
				w.halt()
			}
			assert.Equal(t, test.want, w.wanted(test.run, now))
			assert.Equal(t, test.stopped || test.silence > metricsPatience, cancelled)
		})
	}
}

func TestMetricsSenderEndsWhenNobodyLooks(t *testing.T) {
	a := &App{}
	asked := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.emitSystemMetrics(context.Background(), time.Millisecond, func() bool {
			asked++
			return asked < 3
		})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the sender did not stop")
	}
	assert.Equal(t, 3, asked)
}
