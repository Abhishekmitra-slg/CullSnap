package llm_test

import (
	"bytes"
	"context"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/logger"
	"cullsnap/internal/netguard"
	"cullsnap/internal/secrets"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func customEndpoint(s *llmtest.Server) llm.Endpoint {
	p, _ := llm.ProfileByID(llm.ProfileCustom)
	return s.Endpoint(p, secrets.Key{})
}

func get(t *testing.T, c *llm.Client, ctx context.Context) error {
	t.Helper()
	_, err := c.Do(ctx, llm.Call{Method: http.MethodPost, Path: "/chat/completions", Body: []byte("{}"), Limit: 100})
	return err
}

func TestCheckBaseURL(t *testing.T) {
	tests := []struct {
		in, want string
		plain    bool
		err      error
	}{
		{in: "https://api.openai.com/v1/", want: "https://api.openai.com/v1"},
		{in: "  https://example.com:8443/a/b//  ", want: "https://example.com:8443/a/b"},
		{in: "http://localhost:11434/v1", want: "http://localhost:11434/v1"},
		{in: "http://127.5.5.5/v1", want: "http://127.5.5.5/v1"},
		{in: "http://[::1]:80", want: "http://[::1]:80"},
		{in: "http://192.168.1.5/v1", err: llm.ErrNeedsTLS},
		{in: "http://192.168.1.5/v1", plain: true, want: "http://192.168.1.5/v1"},
		{in: "http://localhost.example.com/", err: llm.ErrNeedsTLS},
		{in: "ftp://example.com", err: llm.ErrBaseURL},
		{in: "example.com/v1", err: llm.ErrBaseURL},
		{in: "https://user:secret@example.com/v1", err: llm.ErrBaseURL},
		{in: "https://example.com/v1?key=secret", err: llm.ErrBaseURL},
		{in: "https://example.com/v1?", err: llm.ErrBaseURL},
		{in: "https://example.com/v1#secret", err: llm.ErrBaseURL},
		{in: "https://example.com/v1#", err: llm.ErrBaseURL},
		{in: "https://:443/v1", err: llm.ErrBaseURL},
		{in: "https://exa mple.com/secret", err: llm.ErrBaseURL},
		{in: "", err: llm.ErrBaseURL},
	}
	for _, tt := range tests {
		got, err := llm.CheckBaseURL(tt.in, tt.plain)
		assert.Equal(t, tt.want, got, tt.in)
		assert.ErrorIs(t, err, tt.err, tt.in)
		if err != nil {
			assert.NotContains(t, err.Error(), "secret")
		}
	}
}

func TestLocal(t *testing.T) {
	for _, tt := range []struct {
		url          string
		plain, local bool
	}{
		{url: "https://api.openai.com/v1"},
		{url: "https://api.openai.com/v1", plain: true},
		{url: "http://localhost:1234/v1", local: true},
		{url: "https://127.0.0.1/v1", local: true},
		{url: "http://10.0.0.2/v1", plain: true, local: true},
	} {
		assert.Equal(t, tt.local, llm.Endpoint{BaseURL: tt.url, PlainHTTP: tt.plain}.Local(), tt.url)
	}
}

func TestPlainAddressRule(t *testing.T) {
	for _, tt := range []struct {
		address           string
		loopback, network bool // whether allowed without and with PlainHTTP
	}{
		{"127.0.0.1:80", true, true},
		{"[::1]:80", true, true},
		{"[::ffff:127.0.0.1]:80", true, true},
		{"192.168.0.10:80", false, true},
		{"10.1.2.3:80", false, true},
		{"172.16.0.1:80", false, true},
		{"[fd00::1]:80", false, true},
		{"169.254.1.1:80", false, true},
		{"[fe80::1%eth0]:80", false, true},
		{"100.64.0.1:80", false, true},
		{"100.127.255.254:80", false, true},
		{"[::ffff:100.100.0.1]:80", false, true},
		{"100.63.255.255:80", false, false},
		{"100.128.0.1:80", false, false},
		{"8.8.8.8:80", false, false},
		{"[2001:4860::1]:80", false, false},
		{"0.0.0.0:80", false, false},
		{"nonsense", false, false},
	} {
		assert.Equal(t, tt.loopback, llm.AllowPlain(false)("tcp", tt.address, nil) == nil, tt.address)
		assert.Equal(t, tt.network, llm.AllowPlain(true)("tcp", tt.address, nil) == nil, tt.address)
	}
}

// An unencrypted request is refused after the name is looked up, and a proxy is
// not asked.
func TestPlainRefusedByDialer(t *testing.T) {
	c, err := llm.NewClient(llm.Endpoint{BaseURL: "http://192.0.2.1/v1", PlainHTTP: true})
	require.NoError(t, err)
	err = get(t, c, context.Background())
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, llm.Unreachable, failed.Kind)
	assert.Equal(t, llm.BilledNo, failed.Billed)
	assert.ErrorIs(t, err, llm.ErrAddress)
}

// R3: a redirect is not followed, so the second server sees nothing.
func TestRedirectIsNotFollowed(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()

	for _, step := range []llmtest.Step{
		llmtest.Redirect(other.URL),
		llmtest.Redirect("http://[::1"), // a target that can't be parsed
		llmtest.Redirect(""),
		llmtest.Raw(http.StatusFound, "text/plain", ""),
		llmtest.KeyEverywhere(http.StatusMovedPermanently),
	} {
		s := llmtest.New(t)
		s.Script(step)
		c, err := llm.NewClient(customEndpoint(s))
		require.NoError(t, err)
		err = get(t, c, context.Background())
		var failed *llm.Error
		require.ErrorAs(t, err, &failed)
		assert.Equal(t, llm.Redirect, failed.Kind)
		assert.Equal(t, llm.BilledNo, failed.Billed)
		assert.Equal(t, 1, s.Count())
	}
	assert.Zero(t, hits.Load())
}

func TestLostConnections(t *testing.T) {
	tests := []struct {
		name         string
		step         llmtest.Step
		stall, total time.Duration
		cancelAfter  time.Duration
		cause        error
	}{
		{name: "stalled", step: llmtest.Silence(), stall: time.Second, total: time.Minute, cause: netguard.ErrStalled},
		{name: "too long", step: llmtest.Silence(), stall: time.Minute, total: time.Second, cause: context.DeadlineExceeded},
		{name: "stopped", step: llmtest.Silence(), stall: time.Minute, total: time.Minute, cancelAfter: time.Second, cause: context.Canceled},
		{name: "dropped", step: llmtest.Drop(), stall: time.Minute, total: time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := llmtest.New(t)
			s.Script(tt.step)
			c, err := llm.NewClient(customEndpoint(s))
			require.NoError(t, err)
			llm.AsRemote(c)
			llm.SetLimits(c, tt.stall, tt.total)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelAfter > 0 {
				time.AfterFunc(tt.cancelAfter, cancel)
			}
			err = get(t, c, ctx)
			var failed *llm.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, llm.Unknown, failed.Kind)
			assert.Equal(t, llm.BilledMaybe, failed.Billed)
			if tt.cause != nil {
				assert.ErrorIs(t, err, tt.cause)
			}
		})
	}
}

// A server on this computer may be quiet for longer than the stall limit.
func TestLocalOnlyTheTotalCounts(t *testing.T) {
	s := llmtest.New(t)
	s.Script(llmtest.Delay(300*time.Millisecond, llmtest.Raw(http.StatusOK, "application/json", "{}")), llmtest.Silence())
	c, err := llm.NewClient(customEndpoint(s))
	require.NoError(t, err)
	llm.SetLimits(c, 50*time.Millisecond, time.Minute)
	require.NoError(t, get(t, c, context.Background()))

	llm.SetLimits(c, 50*time.Millisecond, time.Second)
	started := time.Now()
	require.ErrorIs(t, get(t, c, context.Background()), context.DeadlineExceeded)
	assert.GreaterOrEqual(t, time.Since(started), 900*time.Millisecond)
}

// The host of a custom server is not logged, also when the connection stalls.
func TestStallLogsNoHost(t *testing.T) {
	var log bytes.Buffer
	before := logger.Log
	logger.Log = slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { logger.Log = before }()

	s := llmtest.New(t)
	s.Script(llmtest.Silence())
	c, err := llm.NewClient(customEndpoint(s))
	require.NoError(t, err)
	llm.AsRemote(c)
	llm.SetLimits(c, time.Second, time.Minute)
	require.ErrorIs(t, get(t, c, context.Background()), netguard.ErrStalled)

	assert.Contains(t, log.String(), "connection stalled")
	assert.Contains(t, log.String(), `"name":"custom"`)
	assert.NotContains(t, log.String(), "127.0.0.1")
	assert.NotContains(t, log.String(), "chat/completions")
}

func TestNeverSent(t *testing.T) {
	t.Run("nobody listens", func(t *testing.T) {
		closed := httptest.NewServer(http.NotFoundHandler())
		closed.Close()
		c, err := llm.NewClient(llm.Endpoint{BaseURL: closed.URL})
		require.NoError(t, err)
		assertUnreachable(t, get(t, c, context.Background()), nil)
	})
	t.Run("certificate", func(t *testing.T) {
		s := llmtest.New(t)
		e := customEndpoint(s)
		e.RootCAs = nil
		c, err := llm.NewClient(e)
		require.NoError(t, err)
		assertUnreachable(t, get(t, c, context.Background()), llm.ErrCertificate)
		assert.Zero(t, s.Count())
	})
	t.Run("already stopped", func(t *testing.T) {
		s := llmtest.New(t)
		c, err := llm.NewClient(customEndpoint(s))
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		assertUnreachable(t, get(t, c, ctx), context.Canceled)
		assert.Zero(t, s.Count())
	})
}

func assertUnreachable(t *testing.T, err, cause error) {
	t.Helper()
	var failed *llm.Error
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, llm.Unreachable, failed.Kind)
	assert.Equal(t, llm.BilledNo, failed.Billed)
	if cause != nil {
		assert.ErrorIs(t, err, cause)
	}
}

func TestBoundedReads(t *testing.T) {
	s := llmtest.New(t)
	c, err := llm.NewClient(customEndpoint(s))
	require.NoError(t, err)

	s.Script(llmtest.Huge(101))
	var failed *llm.Error
	require.ErrorAs(t, get(t, c, context.Background()), &failed)
	assert.Equal(t, llm.BadAnswer, failed.Kind)
	assert.Equal(t, llm.BilledMaybe, failed.Billed)

	// A huge error body is dropped and the status speaks.
	s.Script(llmtest.Raw(http.StatusUnauthorized, "application/json", strings.Repeat("x", 1<<20)))
	require.ErrorAs(t, get(t, c, context.Background()), &failed)
	assert.Equal(t, llm.Auth, failed.Kind)
}

// A short placeholder key is not cut out of answers.
func TestShortKeyIsNotScrubbed(t *testing.T) {
	s := llmtest.New(t)
	s.Script(llmtest.Raw(http.StatusOK, "application/json", "a local word"))
	c, err := llm.NewClient(customEndpoint(s))
	require.NoError(t, err)
	reply, err := c.Do(context.Background(), llm.Call{
		Method: http.MethodPost, Path: "/chat/completions", Body: []byte("{}"), Limit: 100,
		Authorize: func(r *http.Request) error { r.Header.Set("Authorization", "Bearer local"); return nil },
	})
	require.NoError(t, err)
	assert.Equal(t, "a local word", reply.Scrub(string(reply.Body)))
}

func TestErrorWithoutStatusHasNoDetail(t *testing.T) {
	e := &llm.Error{Kind: llm.Unknown}
	assert.Equal(t, "llm: no answer", e.Error())
	assert.Empty(t, e.Detail())
	assert.False(t, errors.Is(e, context.Canceled))
}
