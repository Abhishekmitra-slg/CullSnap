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
