package netguard

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newServer sends each chunk after a pause, and then goes quiet if hang is set.
func newServer(t *testing.T, pause time.Duration, chunks int, hang bool) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		for range chunks {
			time.Sleep(pause)
			_, _ = io.WriteString(w, "x")
			flusher.Flush()
		}
		if hang {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	return server
}

func get(ctx context.Context, t *testing.T, url string, stall time.Duration) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := Do(http.DefaultClient, req, stall)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	return string(data), err
}

func TestDo_NoHeaders(t *testing.T) {
	server := newServer(t, 0, 0, true)
	if _, err := get(t.Context(), t, server.URL, 100*time.Millisecond); !errors.Is(err, ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
}

func TestDo_BodyStops(t *testing.T) {
	server := newServer(t, 0, 2, true)
	data, err := get(t.Context(), t, server.URL, 200*time.Millisecond)
	if !errors.Is(err, ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
	if data != "xx" {
		t.Errorf("read %q before the stall", data)
	}
}

func TestDo_SlowButSteady(t *testing.T) {
	// Takes longer in total than the stall limit.
	server := newServer(t, 100*time.Millisecond, 8, false)
	data, err := get(t.Context(), t, server.URL, 500*time.Millisecond)
	if err != nil || data != "xxxxxxxx" {
		t.Errorf("read %q, error %v", data, err)
	}
}

func TestDo_SlowReaderIsNoStall(t *testing.T) {
	server := newServer(t, 0, 3, false)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := Do(http.DefaultClient, req, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	time.Sleep(300 * time.Millisecond)
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Errorf("error = %v", err)
	}
}

func TestDo_CancelledIsNoStall(t *testing.T) {
	server := newServer(t, 0, 1, true)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err := get(ctx, t, server.URL, time.Minute)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrStalled) {
		t.Errorf("error = %v, want only context.Canceled", err)
	}
}

func TestDo_StallLogName(t *testing.T) {
	var log bytes.Buffer
	before := logger.Log
	logger.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { logger.Log = before }()

	server := newServer(t, 0, 0, true)
	host := strings.TrimPrefix(server.URL, "http://")
	_, err := get(WithLogName(t.Context(), "custom"), t, server.URL+"/private", 100*time.Millisecond)
	if !errors.Is(err, ErrStalled) {
		t.Fatalf("error = %v, want ErrStalled", err)
	}
	if got := log.String(); !strings.Contains(got, "name=custom") || strings.Contains(got, host) || strings.Contains(got, "private") {
		t.Errorf("log = %q", got)
	}

	log.Reset()
	_, _ = get(t.Context(), t, server.URL+"/public", 100*time.Millisecond)
	if got := log.String(); !strings.Contains(got, host) || !strings.Contains(got, "public") {
		t.Errorf("log without a name = %q", got)
	}
}
