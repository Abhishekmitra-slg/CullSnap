package jobs

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	os.Exit(m.Run())
}

type shownError string

func (e shownError) Error() string       { return "internal: " + string(e) }
func (e shownError) UserMessage() string { return string(e) }

type recorder struct {
	mu    sync.Mutex
	lists [][]Job
}

func (r *recorder) notify(jobs []Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lists = append(r.lists, jobs)
}

func (r *recorder) sent() [][]Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]Job(nil), r.lists...)
}

func (l *List) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.pending
}

func TestEndStates(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name    string
		ctx     context.Context
		err     error
		problem string
		state   State
		message string
	}{
		{name: "success", ctx: context.Background(), state: Done},
		{name: "error", ctx: context.Background(), err: errors.New("disk on fire"), state: Failed, message: generalFailure},
		{name: "error for the user", ctx: context.Background(), err: fmt.Errorf("wrapped: %w", shownError("The drive is full.")), state: Failed, message: "The drive is full."},
		{name: "cancel", ctx: context.Background(), err: fmt.Errorf("copy: %w", context.Canceled), state: Cancelled},
		{name: "cut short without an error", ctx: stopped, state: Cancelled},
		{name: "error after the context was cancelled", ctx: stopped, err: errors.New("signal: killed"), state: Cancelled},
		{name: "partial failure", ctx: context.Background(), problem: "2 photos failed.", state: Partial, message: "2 photos failed."},
		{name: "partial failure then error", ctx: context.Background(), err: errors.New("disk gone"), problem: "2 photos failed.", state: Failed, message: generalFailure},
		{name: "partial failure then cancel", ctx: stopped, problem: "2 photos failed.", state: Cancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var l List
			h := l.Start("export", "/shoot", "photos", nil)
			func() {
				err := tt.err
				defer h.Finish(tt.ctx, &err)
				if tt.problem != "" {
					h.Problem(tt.problem)
				}
			}()
			h.End(errors.New("a second end does nothing"))

			got := l.Jobs()
			require.Len(t, got, 1)
			assert.Equal(t, tt.state, got[0].State)
			assert.Equal(t, tt.message, got[0].Message)
			assert.NotZero(t, got[0].Ended)
		})
	}
}

func TestFinishAfterPanic(t *testing.T) {
	var l List
	h := l.Start("export", "", "photos", nil)
	assert.PanicsWithValue(t, "boom", func() {
		var err error
		defer h.Finish(context.Background(), &err)
		panic("boom")
	})
	assert.Equal(t, Failed, l.Jobs()[0].State)
}

func TestStop(t *testing.T) {
	var l List
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stoppable := l.Start("analysis", "/shoot", "photos", cancel)
	fixed := l.Start("export", "/shoot", "photos", nil)

	l.Stop(fixed.job.ID)
	l.Stop(999)
	assert.Equal(t, Running, l.Jobs()[1].State)

	l.Stop(stoppable.job.ID)
	require.Error(t, ctx.Err())
	assert.Equal(t, Stopping, l.Jobs()[0].State)

	stoppable.End(errors.New("the helper was killed"))
	assert.Equal(t, Cancelled, l.Jobs()[0].State, "an error after a stop is the stop")
	assert.False(t, l.Jobs()[0].CanStop)
}

func TestFinishedJobsAreCapped(t *testing.T) {
	var l List
	running := l.Start("analysis", "", "photos", nil)
	for range 3 * keepFinished {
		l.Start("scan", "", "photos", nil).End(nil)
	}
	got := l.Jobs()
	require.Len(t, got, keepFinished+1)
	assert.Equal(t, running.job.ID, got[0].ID, "a running job is never dropped")
	assert.Equal(t, int64(3*keepFinished+1), got[len(got)-1].ID)
}

func TestNilHandle(t *testing.T) {
	var h *Handle
	assert.NotPanics(t, func() {
		h.Progress(1, 2, "")
		h.Problem("x")
		h.End(nil)
	})
}

func TestSendingIsThrottledAndStops(t *testing.T) {
	const interval = 50 * time.Millisecond
	var r recorder
	l := &List{Notify: r.notify, interval: interval}
	before := runtime.NumGoroutine()

	start := time.Now()
	h := l.Start("thumbnails", "/shoot", "photos", nil)
	for i := range 1000 {
		h.Progress(int64(i+1), 1000, "")
		if i%100 == 0 {
			time.Sleep(interval / 4)
		}
	}
	h.End(nil)

	require.Eventually(t, l.idle, time.Second, 5*time.Millisecond)
	elapsed := time.Since(start)
	sent := r.sent()
	require.NotEmpty(t, sent)
	assert.LessOrEqual(t, len(sent), int(elapsed/interval)+1)
	last := sent[len(sent)-1]
	require.Len(t, last, 1)
	assert.Equal(t, Done, last[0].State)
	assert.Equal(t, int64(1000), last[0].Done)

	time.Sleep(3 * interval)
	assert.Len(t, r.sent(), len(sent), "an idle list sends nothing")
	assert.LessOrEqual(t, runtime.NumGoroutine(), before)
}

func TestConcurrentUse(t *testing.T) {
	var r recorder
	l := &List{Notify: r.notify, interval: time.Millisecond}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, cancel := context.WithCancel(context.Background())
			defer cancel()
			h := l.Start("scan", "", "photos", cancel)
			for i := range 50 {
				h.Progress(int64(i), 50, "")
				l.Jobs()
			}
			l.Stop(h.job.ID)
			h.End(nil)
		}()
	}
	wg.Wait()
	require.Eventually(t, l.idle, time.Second, time.Millisecond)
	sent := r.sent()
	for _, job := range sent[len(sent)-1] {
		assert.NotEqual(t, Running, job.State)
	}
}

func TestPause(t *testing.T) {
	tests := []struct {
		name      string
		pausable  bool
		stopAfter bool
		want      State
		cancels   int
	}{
		{name: "pausable work ends as paused", pausable: true, want: Paused, cancels: 1},
		{name: "a stop after the pause counts", pausable: true, stopAfter: true, want: Cancelled, cancels: 2},
		{name: "work that loses its results is left alone", want: Done},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			list := &List{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cancels := 0
			job := list.Start("analysis", "/photos", "photos", func() {
				cancels++
				cancel()
			})
			if test.pausable {
				job.AllowPause()
			}
			id := list.Jobs()[0].ID

			list.Pause(id)
			if test.stopAfter {
				list.Stop(id)
			}
			job.Finish(ctx, nil)

			got := list.Jobs()[0]
			if got.State != test.want || cancels != test.cancels || got.CanPause {
				t.Errorf("state %q after %d cancels, can pause %v; want %q after %d",
					got.State, cancels, got.CanPause, test.want, test.cancels)
			}
		})
	}
}

func TestReportFailures(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name      string
		ctx       context.Context
		succeeded int
		state     State
	}{
		{name: "nothing worked", ctx: context.Background(), state: Failed},
		{name: "some worked", ctx: context.Background(), succeeded: 2, state: Partial},
		{name: "after a cancel the end decides", ctx: stopped, state: Cancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var list List
			job := list.Start("kind", "dir", "photos", nil)
			job.ReportFailures(tt.ctx, tt.succeeded, "Some could not be done.")
			err := tt.ctx.Err()
			job.Finish(tt.ctx, &err)

			ended := list.Jobs()[0]
			assert.Equal(t, tt.state, ended.State)
			if tt.state != Cancelled {
				assert.Equal(t, "Some could not be done.", ended.Message)
			}
		})
	}
}
