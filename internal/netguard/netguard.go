// Package netguard keeps a connection that goes quiet from blocking forever. A total
// timeout cannot do that for downloads, which need a long one.
package netguard

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ErrStalled reports a request that received nothing for too long.
var ErrStalled = errors.New("the connection stopped receiving data")

type logNameKey struct{}

// WithLogName makes a stall of a request with this context be logged under name,
// instead of its host and path: an address that the person typed in is private.
func WithLogName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, logNameKey{}, name)
}

// Do sends req with client, and fails with ErrStalled if the headers do not arrive
// within stall, or if a read of the body waits that long for data. Only time spent
// waiting for the server counts, so a caller may take as long as it likes between
// reads. The total timeouts of client and of the context of req still apply.
//
// As with client.Do, the caller must close the body of the response.
func Do(client *http.Client, req *http.Request, stall time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(stall, func() {
		logStall(req, stall)
		cancel(ErrStalled)
	})

	resp, err := client.Do(req.WithContext(ctx)) //nolint:bodyclose,gosec // the caller closes it
	timer.Stop()
	if err != nil {
		err = stalledError(ctx, err)
		cancel(nil)
		return nil, err
	}
	resp.Body = &body{ReadCloser: resp.Body, ctx: ctx, cancel: cancel, timer: timer, stall: stall}
	return resp, nil
}

func logStall(req *http.Request, after time.Duration) {
	if logger.Log == nil {
		return
	}
	if name, ok := req.Context().Value(logNameKey{}).(string); ok {
		logger.Log.Debug("netguard: connection stalled", "name", name, "after", after)
		return
	}
	// Not the whole URL, whose query can hold secrets.
	logger.Log.Debug("netguard: connection stalled", "host", req.URL.Host, "path", req.URL.Path, "after", after)
}

// stalledError marks err with ErrStalled if the stall timer is what caused it.
func stalledError(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), ErrStalled) && !errors.Is(err, ErrStalled) {
		return fmt.Errorf("%w: %w", ErrStalled, err)
	}
	return err
}

// body runs the stall timer while a read is waiting.
type body struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
	stall  time.Duration
}

func (b *body) Read(p []byte) (int, error) {
	b.timer.Reset(b.stall)
	n, err := b.ReadCloser.Read(p)
	b.timer.Stop()
	if err != nil && !errors.Is(err, io.EOF) {
		err = stalledError(b.ctx, err)
	}
	return n, err
}

// Close stops the timer and releases the request.
func (b *body) Close() error {
	b.timer.Stop()
	err := b.ReadCloser.Close()
	b.cancel(nil) // after closing, so that a finished connection can be used again
	return err
}
