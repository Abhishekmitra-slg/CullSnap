package cli

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"net"
	"os"
	"strings"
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

// served sends one command with no input and returns what came back.
func served(t *testing.T, hello pipe.Hello, invoke invoker) (out, said string, code int) {
	t.Helper()
	app, program := net.Pipe()
	defer func() { _ = program.Close() }()
	go func() {
		defer func() { _ = app.Close() }()
		serve(context.Background(), app, &hello, invoke)
	}()
	require.NoError(t, pipe.WriteFrame(program, pipe.FrameEnd, nil))
	for {
		kind, data, err := pipe.ReadFrame(program, pipe.MaxFrame)
		require.NoError(t, err)
		switch kind {
		case pipe.FrameOutput:
			out += string(data)
		case pipe.FrameError:
			said += string(data)
		case pipe.FrameExit:
			return out, said, int(data[0])
		}
	}
}

func replies(json string) invoker {
	return func(context.Context, string, []byte) (actions.Reply, error) {
		return actions.Reply{JSON: []byte(json)}, nil
	}
}

func TestTheExitCodeSaysWhatBecameOfARequest(t *testing.T) {
	for status, want := range map[string]int{
		actions.RequestWaiting: pipe.ExitWaiting, actions.RequestDeclined: pipe.ExitDeclined, actions.RequestDone: pipe.ExitDone,
	} {
		_, _, code := served(t, pipe.Hello{Args: []string{"requests", "status", "r1"}}, replies(`{"status":"`+status+`"}`))
		assert.Equal(t, want, code, status)
	}
}

func TestATerminalGetsNothingThatWritesToIt(t *testing.T) {
	const bad = "\u009b\u202e"
	line := pipe.Hello{Args: []string{"photos", "list", "--json"}, TTY: true}
	out, _, _ := served(t, line, replies(`{"path":"`+bad+`"}`))
	assert.NotContains(t, out, "\u009b")
	assert.NotContains(t, out, "\u202e")

	_, said, code := served(t, pipe.Hello{Args: []string{"photos", "list"}}, func(context.Context, string, []byte) (actions.Reply, error) {
		return actions.Reply{}, actions.Errorf(actions.CodeUnknownID, "there is no photo %s", bad+"\x1b")
	})
	assert.Equal(t, pipe.ExitFailed, code)
	assert.Contains(t, said, "there is no photo")
	assert.False(t, strings.ContainsAny(said, bad+"\x1b"), "%q", said)
}

func TestAProgramThatLeavesEndsItsCall(t *testing.T) {
	app, program := net.Pipe()
	defer func() { _ = app.Close() }()
	started, ended := make(chan struct{}), make(chan struct{})
	go serve(context.Background(), app, &pipe.Hello{Args: []string{"photos", "list"}},
		func(ctx context.Context, _ string, _ []byte) (actions.Reply, error) {
			close(started)
			<-ctx.Done()
			close(ended)
			return actions.Reply{}, ctx.Err()
		})
	require.NoError(t, pipe.WriteFrame(program, pipe.FrameEnd, nil))
	<-started
	require.NoError(t, program.Close())
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the call goes on")
	}
}

func TestRequestsWaitAsksUntilThePersonHasAnswered(t *testing.T) {
	old := askEvery
	t.Cleanup(func() { askEvery = old })
	askEvery = 10 * time.Millisecond

	answered := func(after int, status string) (invoker, *int) {
		asked := new(int)
		return func(_ context.Context, tool string, raw []byte) (actions.Reply, error) {
			*asked++
			assert.Equal(t, requestsTool, tool)
			assert.JSONEq(t, `{"request":"r1"}`, string(raw))
			if *asked < after {
				return actions.Reply{JSON: []byte(`{"status":"waiting"}`)}, nil
			}
			return actions.Reply{JSON: []byte(`{"status":"` + status + `"}`)}, nil
		}, asked
	}
	line := func(args ...string) pipe.Hello {
		return pipe.Hello{Args: append([]string{"requests", "wait", "r1"}, args...)}
	}

	invoke, asked := answered(3, actions.RequestDeclined)
	_, said, code := served(t, line(), invoke)
	assert.Equal(t, pipe.ExitDeclined, code, said)
	assert.Equal(t, 3, *asked)

	invoke, asked = answered(1000, "")
	start := time.Now()
	_, said, code = served(t, line("--timeout", "100ms"), invoke)
	assert.Equal(t, pipe.ExitWaiting, code, said)
	assert.GreaterOrEqual(t, time.Since(start), 100*time.Millisecond)
	assert.Less(t, *asked, 20, "it paused between asking")

	// `requests status` asks once and knows no --timeout.
	invoke, asked = answered(1000, "")
	_, _, code = served(t, pipe.Hello{Args: []string{"requests", "status", "r1"}}, invoke)
	assert.Equal(t, pipe.ExitWaiting, code)
	assert.Equal(t, 1, *asked)
	for _, wrong := range [][]string{
		{"requests", "status", "r1", "--timeout", "1m"},
		{"requests", "wait", "r1", "--timeout", "soon"},
		{"requests", "wait", "r1", "--timeout", "48h"},
		{"requests", "wait", "r1", "--timeout=-1s"},
	} {
		_, _, code = served(t, pipe.Hello{Args: wrong}, invoke)
		assert.Equal(t, pipe.ExitUsage, code, wrong)
	}

	out, _, code := served(t, pipe.Hello{Args: []string{"requests", "wait", "--help"}}, invoke)
	assert.Equal(t, pipe.ExitDone, code)
	assert.Contains(t, out, "--timeout")
}

// Waiting for an answer may take longer than any other command.
func TestWaitingIsNotCutOffAfterTheTimeOfACall(t *testing.T) {
	var left time.Duration
	invoke := func(ctx context.Context, _ string, _ []byte) (actions.Reply, error) {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		left = time.Until(deadline)
		return actions.Reply{JSON: []byte(`{"status":"done"}`)}, nil
	}
	served(t, pipe.Hello{Args: []string{"requests", "wait", "r1", "--timeout", "10m"}}, invoke)
	assert.Greater(t, left, 10*time.Minute)
}
