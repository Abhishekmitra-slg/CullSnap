package llm

import (
	"bytes"
	"context"
	"crypto/tls"
	"cullsnap/internal/logger"
	"cullsnap/internal/netguard"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// stallLimit is long, because a thinking model is quiet that long.
	stallLimit   = 120 * time.Second
	requestLimit = 5 * time.Minute

	// The most bytes that are read of an answer, a model list and an error.
	MaxAnswerBytes    = 1 << 20
	MaxModelListBytes = 16 << 20
	maxErrorBytes     = 64 << 10

	maxHeaderBytes = 64 << 10
	maxRetryAfter  = 24 * time.Hour
	userAgent      = "CullSnap"
)

// Client is the one guarded way to a provider, shared by the adapters. It follows
// no redirect, bounds what it reads, never wraps an error of the connection
// (those can quote what the server sent) and removes the key from all that the
// server says.
type Client struct {
	endpoint     Endpoint
	base         string
	http         *http.Client
	stall, total time.Duration
	local        bool // Endpoint.Local
}

// NewClient checks the endpoint and builds its transport.
func NewClient(e Endpoint) (*Client, error) {
	base, err := CheckBaseURL(e.BaseURL, e.PlainHTTP)
	if err != nil {
		return nil, err
	}
	e.BaseURL = base
	return &Client{endpoint: e, base: base, http: newHTTPClient(e), stall: stallLimit, total: requestLimit, local: e.Local()}, nil
}

// Endpoint returns the endpoint with its checked base URL.
func (c *Client) Endpoint() Endpoint { return c.endpoint }

func newHTTPClient(e Endpoint) *http.Client {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	t := &http.Transport{
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: e.RootCAs},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    30 * time.Second,
		IdleConnTimeout:        90 * time.Second,
		MaxIdleConnsPerHost:    8,
		MaxResponseHeaderBytes: maxHeaderBytes,
	}
	if strings.HasPrefix(e.BaseURL, "http:") {
		// No proxy: it would see the key. The dialer sees the address after the
		// name is looked up, so a name can't lead elsewhere.
		dialer.Control = allowPlain(e.PlainHTTP)
	} else {
		t.Proxy = http.ProxyFromEnvironment
	}
	t.DialContext = dialer.DialContext
	return &http.Client{
		Transport:     noLocation{t},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// sharedRange is 100.64.0.0/10, which Tailscale and other private networks use.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// allowPlain refuses every address that an unencrypted connection must not go to.
func allowPlain(network bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrAddress
		}
		addr := ap.Addr().Unmap()
		if addr.IsLoopback() || network && (addr.IsPrivate() || addr.IsLinkLocalUnicast() || sharedRange.Contains(addr)) {
			return nil
		}
		return ErrAddress
	}
}

// noLocation removes the target of a redirect. None is followed, and a target
// that can't be parsed would otherwise turn into an error that quotes it.
type noLocation struct{ next http.RoundTripper }

func (t noLocation) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if resp != nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Header.Del("Location")
	}
	return resp, err
}

// ProviderError is what an adapter reads from the body of an error.
type ProviderError struct{ Code, Param, Message string }

// Call is one request of an adapter.
type Call struct {
	Method string
	Path   string // added to the base URL
	Body   []byte // JSON, or nil
	Limit  int64  // most bytes of an answer
	Model  string // for the log
	// Header holds what an API asks of every request and is no secret, such as
	// its version. It is apart from Authorize, whose headers are cut out of all
	// that the server says.
	Header http.Header

	// Authorize adds the key to the request, after it has compared the request's
	// host with the endpoint's. Every header that it adds is treated as secret.
	Authorize func(*http.Request) error
	// ReadError reads the body of an answer that is not a success.
	ReadError func([]byte) ProviderError
}

// Reply is a successful answer, of which the adapter still has to make sense.
type Reply struct {
	Body []byte

	status  int
	started time.Time
	model   string
	profile string
	redact  redactor
}

// Scrub removes the key from a text of a successful answer. A key shorter than
// any provider's is left: such a placeholder of a local server would be cut out
// of ordinary words.
func (r *Reply) Scrub(s string) string { return r.redact.long().text(s) }

// Fail is the error for an answer that arrived and can't be used.
func (r *Reply) Fail(kind Kind, billed Billed, p ProviderError) *Error {
	e := newError(kind, billed, r.status, p, r.redact)
	logRequest(r.profile, r.model, r.status, kind.String(), time.Since(r.started), Usage{}, r.redact)
	return e
}

// Done logs a request that was answered.
func (r *Reply) Done(u Usage) {
	logRequest(r.profile, r.model, r.status, "ok", time.Since(r.started), u, r.redact)
}

func newError(kind Kind, billed Billed, status int, p ProviderError, red redactor) *Error {
	e := &Error{Kind: kind, Billed: billed, Status: status, Code: red.name(p.Code), Param: red.name(p.Param)}
	if detail := red.detail(p.Message); detail != "" {
		e.message = func() string { return detail }
	}
	return e
}

// logRequest never gets a URL, a header or a body. The host is not logged: the
// profile is, which is "custom" for a server of the person's own.
func logRequest(profile, model string, status int, kind string, took time.Duration, u Usage, red redactor) {
	if logger.Log != nil {
		logger.Log.Debug("llm: request", "profile", profile, "model", red.text(model), "status", status, "kind", kind,
			"duration", took.Round(time.Millisecond), "inputTokens", u.Input, "outputTokens", u.Output)
	}
}

// sent follows how far a request got.
type sent struct{ started, failed atomic.Bool }

// maybe reports whether the server may have the whole request.
func (s *sent) maybe() bool { return s.started.Load() && !s.failed.Load() }

// Do sends a request and returns its answer if the status is 200. Every other
// outcome is a *Error.
func (c *Client) Do(ctx context.Context, call Call) (*Reply, error) {
	started := time.Now()
	var red redactor
	fail := func(e *Error) (*Reply, error) {
		logRequest(c.endpoint.Profile.ID, call.Model, e.Status, e.Kind.String(), time.Since(started), Usage{}, red)
		return nil, e
	}
	if err := ctx.Err(); err != nil {
		return fail(&Error{Kind: Unreachable, Billed: BilledNo, cause: err})
	}

	limited, cancel := context.WithTimeout(ctx, c.total)
	defer cancel()
	var progress sent
	traced := httptrace.WithClientTrace(limited, &httptrace.ClientTrace{
		// The transport can send a request again by itself (HTTP/2, a refused
		// stream). What became of an earlier try says nothing about the next one.
		GotConn: func(httptrace.GotConnInfo) {
			progress.started.Store(false)
			progress.failed.Store(false)
		},
		WroteHeaders: func() { progress.started.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err != nil {
				progress.failed.Store(true)
			}
		},
	})

	var body io.Reader
	if call.Body != nil {
		body = bytes.NewReader(call.Body)
	}
	// A stall is logged under the profile: a custom host must not be in the log.
	traced = netguard.WithLogName(traced, c.endpoint.Profile.ID)
	req, err := http.NewRequestWithContext(traced, call.Method, c.base+call.Path, body)
	if err != nil {
		return fail(&Error{Kind: Unreachable, Billed: BilledNo, cause: ErrBaseURL})
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if call.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, values := range call.Header {
		req.Header[http.CanonicalHeaderKey(name)] = values
	}
	if call.Authorize != nil {
		before := req.Header.Clone()
		if err := call.Authorize(req); err != nil {
			return fail(&Error{Kind: Auth, Billed: BilledNo})
		}
		for name, values := range req.Header {
			if _, had := before[name]; !had {
				for _, v := range values {
					// Of "Bearer x" the secret is x.
					red.add(v[strings.LastIndexByte(v, ' ')+1:])
				}
			}
		}
	}

	// A lost connection after a POST leaves the bill open; a GET costs nothing.
	lost := func(cause error) *Error {
		e := &Error{Kind: Unreachable, Billed: BilledNo, cause: safeCause(ctx, limited, cause)}
		if progress.maybe() {
			e.Kind = Unknown
			if call.Method != http.MethodGet {
				e.Billed = BilledMaybe
			}
		}
		return e
	}

	stall := c.stall
	if c.local {
		// A server of the person's own can need minutes to load its model, and
		// costs nothing meanwhile: only the total counts. The stall limit lies
		// beyond it, so that the two never fire together.
		stall = c.total + time.Minute
	}
	resp, err := netguard.Do(c.http, req, stall)
	if err != nil {
		return fail(lost(err))
	}
	defer resp.Body.Close() //nolint:errcheck // nothing to do about it

	if resp.StatusCode != http.StatusOK {
		var p ProviderError
		// A body that can't be read or is too large leaves the status to speak.
		if data, over, err := readBounded(resp.Body, maxErrorBytes); err == nil && !over && call.ReadError != nil {
			p = call.ReadError(data)
		}
		kind, billed := statusKind(resp.StatusCode, p.Code)
		e := newError(kind, billed, resp.StatusCode, p, red)
		e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), time.Now())
		return fail(e)
	}

	data, over, err := readBounded(resp.Body, call.Limit)
	if err != nil {
		e := lost(err)
		e.Kind, e.Status = Unknown, resp.StatusCode
		if call.Method != http.MethodGet {
			e.Billed = BilledMaybe
		}
		return fail(e)
	}
	if over {
		return fail(&Error{Kind: BadAnswer, Billed: BilledMaybe, Status: resp.StatusCode})
	}
	return &Reply{
		Body: data, status: resp.StatusCode, started: started,
		model: call.Model, profile: c.endpoint.Profile.ID, redact: red,
	}, nil
}

// readBounded reads at most limit bytes and says whether there were more.
func readBounded(r io.Reader, limit int64) (data []byte, over bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, true, nil
	}
	return data, false, err
}

// safeCause keeps of a connection's error only what carries no text of a server.
func safeCause(ctx, limited context.Context, err error) error {
	var certificate *tls.CertificateVerificationError
	var parse *url.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, netguard.ErrStalled):
		return netguard.ErrStalled
	case limited.Err() != nil:
		return limited.Err()
	case errors.Is(err, ErrAddress):
		return ErrAddress
	case errors.As(err, &certificate):
		return ErrCertificate
	case errors.As(err, &parse) && parse.Timeout():
		return context.DeadlineExceeded
	}
	return nil
}

// retryAfter reads the header of that name: seconds or a date.
func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	var wait time.Duration
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		wait = time.Duration(min(seconds, int64(maxRetryAfter/time.Second))) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		wait = at.Sub(now)
	}
	return min(max(wait, 0), maxRetryAfter)
}
