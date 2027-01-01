package agent

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agent")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// talk is a Conversation of the tests.
type talk struct {
	prompt func(context.Context) (Turn, error)
	reason *EndedError // set before the conversation ends
	done   chan struct{}
	once   sync.Once
	closed atomic.Bool
}

func newTalk() *talk {
	return &talk{
		done:   make(chan struct{}),
		prompt: func(context.Context) (Turn, error) { return Turn{Stop: StopEndTurn}, nil },
	}
}

func (t *talk) Prompt(ctx context.Context, _ []Block) (Turn, error) { return t.prompt(ctx) }
func (t *talk) Cancel()                                             {}
func (t *talk) Models() ([]Model, string)                           { return nil, "" }
func (t *talk) SetModel(context.Context, string) error              { return nil }
func (t *talk) Done() <-chan struct{}                               { return t.done }

func (t *talk) Err() *EndedError {
	select {
	case <-t.done:
		return t.reason
	default:
		return nil
	}
}

func (t *talk) Close(context.Context) error {
	t.closed.Store(true)
	t.end()
	return nil
}
func (t *talk) end() { t.once.Do(func() { close(t.done) }) }

// opener hands out the conversations of a test and counts what was released.
type opener struct {
	mu       sync.Mutex
	opened   []*talk
	released int
	states   []State
	reasons  []string
	next     func() (*talk, error)
}

func (o *opener) open(context.Context, string) (Conversation, func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	conversation := newTalk()
	if o.next != nil {
		var err error
		if conversation, err = o.next(); err != nil {
			return nil, nil, err
		}
	}
	o.opened = append(o.opened, conversation)
	return conversation, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.released++
	}, nil
}

func (o *opener) onState(state State, reason string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.states = append(o.states, state)
	o.reasons = append(o.reasons, reason)
}

func (o *opener) counts() (opened, released int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.opened), o.released
}

func (o *opener) session(t *testing.T, idle, turn time.Duration) *Session {
	t.Helper()
	s := NewSession(SessionConfig{Open: o.open, OnState: o.onState, Idle: idle, TurnLimit: turn})
	t.Cleanup(func() { assert.NoError(t, s.Close(context.Background())) })
	return s
}

func TestSessionStartsOnceAndIsReused(t *testing.T) {
	o := &opener{}
	s := o.session(t, 0, 0)
	assert.Equal(t, StateOff, s.State())
	for range 2 {
		_, err := s.Prompt(context.Background(), nil)
		require.NoError(t, err)
	}
	opened, _ := o.counts()
	assert.Equal(t, 1, opened)
	assert.Equal(t, []State{StateStarting, StateWorking, StateReady, StateWorking, StateReady}, o.states)
}

func TestSessionEndsAtRest(t *testing.T) {
	o := &opener{}
	s := o.session(t, 20*time.Millisecond, 0)
	_, err := s.Prompt(context.Background(), nil)
	require.NoError(t, err)
	assert.Eventually(t, func() bool { _, released := o.counts(); return released == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, StateOff, s.State())
	assert.True(t, o.opened[0].closed.Load())
}

func TestSessionNoticesAnEndAtRestAndStartsAnewOnlyWhenAsked(t *testing.T) {
	o := &opener{}
	s := o.session(t, 0, 0)
	_, err := s.Prompt(context.Background(), nil)
	require.NoError(t, err)
	o.opened[0].end()
	assert.Eventually(t, func() bool { return s.State() == StateEnded }, 5*time.Second, 5*time.Millisecond)
	opened, _ := o.counts()
	assert.Equal(t, 1, opened, "no silent restart")
	_, err = s.Prompt(context.Background(), nil)
	require.NoError(t, err)
	opened, _ = o.counts()
	assert.Equal(t, 2, opened)
	// The state is set before the old conversation is released.
	assert.Eventually(t, func() bool { _, released := o.counts(); return released == 1 }, 5*time.Second, 5*time.Millisecond)
}

func TestSessionStopAndTurnLimit(t *testing.T) {
	waits := func() (*talk, error) {
		conversation := newTalk()
		conversation.prompt = func(ctx context.Context) (Turn, error) {
			<-ctx.Done()
			return Turn{Stop: StopCancelled}, nil
		}
		return conversation, nil
	}
	t.Run("stop", func(t *testing.T) {
		o := &opener{next: waits}
		s := o.session(t, 0, 0)
		answered := make(chan Turn, 1)
		go func() {
			turn, err := s.Prompt(context.Background(), nil)
			assert.NoError(t, err)
			answered <- turn
		}()
		require.Eventually(t, func() bool { return s.State() == StateWorking }, 5*time.Second, time.Millisecond)
		_, err := s.Prompt(context.Background(), nil)
		assert.ErrorIs(t, err, ErrBusy)
		s.Stop()
		assert.Equal(t, StopCancelled, (<-answered).Stop)
		assert.Equal(t, StateReady, s.State())
		assert.Contains(t, o.states, StateStopping)
	})
	t.Run("limit", func(t *testing.T) {
		o := &opener{next: waits}
		turn, err := o.session(t, 0, 20*time.Millisecond).Prompt(context.Background(), nil)
		require.NoError(t, err)
		assert.Equal(t, StopTurnLimit, turn.Stop)
	})
}

func TestSessionStartFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		state  State
		reason string
	}{
		"sign in": {&SignInError{}, StateSignIn, ""},
		"ended":   {&EndedError{Reason: "It broke"}, StateEnded, "It broke"},
		"other":   {errors.New("disk full"), StateEnded, "The assistant could not be started"},
	} {
		t.Run(name, func(t *testing.T) {
			o := &opener{next: func() (*talk, error) { return nil, tc.err }}
			s := o.session(t, 0, 0)
			_, err := s.Prompt(context.Background(), nil)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.state, s.State())
			assert.Equal(t, tc.reason, o.reasons[len(o.reasons)-1])
		})
	}
	t.Run("stopped while starting", func(t *testing.T) {
		started := make(chan struct{})
		s := NewSession(SessionConfig{Open: func(ctx context.Context, _ string) (Conversation, func(), error) {
			close(started)
			<-ctx.Done()
			return nil, nil, ctx.Err()
		}})
		go func() {
			<-started
			s.Stop()
		}()
		_, err := s.Prompt(context.Background(), nil)
		assert.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, StateOff, s.State())
	})
}

func TestSessionSignIn(t *testing.T) {
	o := &opener{}
	s := o.session(t, 0, 0)
	require.NoError(t, s.SignIn(context.Background(), "api-key"))
	require.NoError(t, s.SignIn(context.Background(), "api-key"))
	assert.Equal(t, StateReady, s.State())
	opened, _ := o.counts()
	assert.Equal(t, 1, opened)
}

func TestSessionConversationEndsMidTurn(t *testing.T) {
	o := &opener{next: func() (*talk, error) {
		conversation := newTalk()
		conversation.prompt = func(context.Context) (Turn, error) {
			return Turn{}, &EndedError{Reason: "It used a tool of its own"}
		}
		return conversation, nil
	}}
	s := o.session(t, 0, 0)
	_, err := s.Prompt(context.Background(), nil)
	var ended *EndedError
	require.ErrorAs(t, err, &ended)
	assert.Equal(t, StateEnded, s.State())
	_, released := o.counts()
	assert.Equal(t, 1, released)
}

func TestSessionCloseStopsAndReleases(t *testing.T) {
	working := make(chan struct{})
	o := &opener{next: func() (*talk, error) {
		conversation := newTalk()
		conversation.prompt = func(ctx context.Context) (Turn, error) {
			close(working)
			<-ctx.Done()
			return Turn{Stop: StopCancelled}, nil
		}
		return conversation, nil
	}}
	s := o.session(t, 0, 0)
	go func() { _, _ = s.Prompt(context.Background(), nil) }()
	<-working
	require.NoError(t, s.Close(context.Background()))
	opened, released := o.counts()
	assert.Equal(t, opened, released)
	_, err := s.Prompt(context.Background(), nil)
	assert.ErrorIs(t, err, ErrClosed)
}

func TestSessionKeepsTheReasonOfAnEnd(t *testing.T) {
	const reason = "It used a tool of its own"
	last := func(o *opener) string {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.reasons[len(o.reasons)-1]
	}
	t.Run("at rest", func(t *testing.T) {
		o := &opener{}
		s := o.session(t, 0, 0)
		_, err := s.Prompt(context.Background(), nil)
		require.NoError(t, err)
		o.opened[0].reason = &EndedError{Reason: reason}
		o.opened[0].end()
		assert.Eventually(t, func() bool { return s.State() == StateEnded }, 5*time.Second, time.Millisecond)
		assert.Equal(t, reason, last(o))
	})
	t.Run("as the turn returns", func(t *testing.T) {
		o := &opener{next: func() (*talk, error) {
			conversation := newTalk()
			conversation.prompt = func(context.Context) (Turn, error) {
				conversation.reason = &EndedError{Reason: reason}
				conversation.end()
				return Turn{Stop: StopEndTurn}, nil
			}
			return conversation, nil
		}}
		s := o.session(t, 0, 0)
		_, err := s.Prompt(context.Background(), nil)
		require.NoError(t, err)
		assert.Eventually(t, func() bool { return s.State() == StateEnded }, 5*time.Second, time.Millisecond)
		assert.Equal(t, reason, last(o))
		assert.Eventually(t, func() bool { _, released := o.counts(); return released == 1 }, 5*time.Second, time.Millisecond)
	})
}

func TestSessionSignInAskedAtThePrompt(t *testing.T) {
	o := &opener{next: func() (*talk, error) {
		conversation := newTalk()
		conversation.prompt = func(context.Context) (Turn, error) { return Turn{}, &SignInError{} }
		return conversation, nil
	}}
	s := o.session(t, 0, 0)
	_, err := s.Prompt(context.Background(), nil)
	var signIn *SignInError
	require.ErrorAs(t, err, &signIn)
	assert.Equal(t, StateSignIn, s.State())
	_, released := o.counts()
	assert.Equal(t, 1, released)
}

// Close does not wait for a turn whose agent answers only when it is ended.
func TestSessionCloseEndsADeafAgent(t *testing.T) {
	working := make(chan struct{})
	o := &opener{next: func() (*talk, error) {
		conversation := newTalk()
		conversation.prompt = func(context.Context) (Turn, error) {
			close(working)
			<-conversation.done
			return Turn{}, &EndedError{Reason: "closed"}
		}
		return conversation, nil
	}}
	s := o.session(t, 0, 0)
	go func() { _, _ = s.Prompt(context.Background(), nil) }()
	<-working
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, s.Close(ctx))
	_, released := o.counts()
	assert.Equal(t, 1, released)
}

// A conversation that opens as the session closes is ended before it is released.
func TestSessionClosedWhileStarting(t *testing.T) {
	conversation := newTalk()
	opening := make(chan struct{})
	var closedAtRelease atomic.Bool
	s := NewSession(SessionConfig{Open: func(ctx context.Context, _ string) (Conversation, func(), error) {
		close(opening)
		<-ctx.Done()
		return conversation, func() { closedAtRelease.Store(conversation.closed.Load()) }, nil
	}})
	answered := make(chan error, 1)
	go func() {
		_, err := s.Prompt(context.Background(), nil)
		answered <- err
	}()
	<-opening
	require.NoError(t, s.Close(context.Background()))
	assert.ErrorIs(t, <-answered, ErrClosed)
	assert.True(t, closedAtRelease.Load())
}
