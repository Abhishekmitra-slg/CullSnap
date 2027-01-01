package llm

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Kind is what a failure means for a run.
type Kind int

// The kinds of failure. Unknown means that a request was sent and no answer came,
// so it may have been billed.
const (
	Auth Kind = iota + 1
	NoCredit
	NoModel
	BadRequest
	TooLarge
	RateLimit
	Unavailable
	Unreachable
	Unknown
	Redirect
	BadAnswer
)

var kindNames = map[Kind]string{
	Auth:        "key refused",
	NoCredit:    "no credit",
	NoModel:     "no such model",
	BadRequest:  "bad request",
	TooLarge:    "request too large",
	RateLimit:   "rate limit",
	Unavailable: "provider unavailable",
	Unreachable: "provider unreachable",
	Unknown:     "no answer",
	Redirect:    "redirect",
	BadAnswer:   "unreadable answer",
}

func (k Kind) String() string {
	if name, ok := kindNames[k]; ok {
		return name
	}
	return "failure"
}

// Billed says whether a failed request can have cost money.
type Billed int

// The zero value is BilledMaybe, so that money is never released by omission.
const (
	BilledMaybe Billed = iota
	BilledNo
)

// Causes that an *Error can wrap. They carry no text from a server.
var (
	// ErrCertificate means that the server's certificate was not accepted.
	ErrCertificate = errors.New("llm: the server's certificate is not trusted")
	// ErrAddress means that an unencrypted connection led to an address that is
	// not allowed for it.
	ErrAddress = errors.New("llm: unencrypted connections are not allowed to this address")
)

// Error is a failed request. Its text holds the kind, the status and the
// provider's code only. The provider's own words can repeat a part of the key or
// of the request: they are never logged or wrapped, and only Detail returns them.
type Error struct {
	Kind       Kind
	Status     int
	Code       string // the provider's code, [A-Za-z0-9_.-]{0,64}, else ""
	Param      string // the parameter it complains about, same alphabet
	RetryAfter time.Duration
	Billed     Billed

	message func() string // a function, so that no formatting can print it
	cause   error         // only context errors and sentinels
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("llm: " + e.Kind.String())
	if e.Status != 0 {
		fmt.Fprintf(&b, " (status %d", e.Status)
		if e.Code != "" {
			b.WriteString(", code " + e.Code)
		}
		b.WriteString(")")
	}
	return b.String()
}

// GoString keeps %#v from printing more than Error does.
func (e *Error) GoString() string { return e.Error() }

// Unwrap returns the cause, if it is one that may be shown.
func (e *Error) Unwrap() error { return e.cause }

// Detail returns the provider's words, at most 300 characters and without the key,
// for the connection test's dialog. They must not be logged or stored.
func (e *Error) Detail() string {
	if e.message == nil {
		return ""
	}
	return e.message()
}

// The dialect fields that an error can complain about.
const (
	FieldEffort = "effort"
	FieldTokens = "tokens"
	FieldAnswer = "answer"
)

// DialectField tells which part of a Dialect the parameter of an error names, or
// "" if it names none.
func DialectField(param string) string {
	switch {
	case strings.HasPrefix(param, "reasoning"):
		return FieldEffort
	case param == MaxTokens || param == MaxCompletionTokens:
		return FieldTokens
	case strings.HasPrefix(param, "response_format"):
		return FieldAnswer
	}
	return ""
}

// statusKind is the kind of an answer with a status other than 200.
func statusKind(status int, code string) (Kind, Billed) {
	switch {
	case status >= 300 && status < 400:
		return Redirect, BilledNo
	case code == "billing_error" || code == "enforced_spend_limit_reached" || (status == http.StatusTooManyRequests && code == "insufficient_quota"):
		return NoCredit, BilledNo
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return Auth, BilledNo
	case http.StatusPaymentRequired:
		return NoCredit, BilledNo
	case http.StatusNotFound:
		return NoModel, BilledNo
	case http.StatusRequestEntityTooLarge:
		return TooLarge, BilledNo
	case http.StatusTooManyRequests:
		return RateLimit, BilledNo
	}
	switch {
	// The request ran and then took too long, so it may be billed.
	case status == http.StatusGatewayTimeout || code == "timeout_error":
		return Unavailable, BilledMaybe
	case status >= 500:
		return Unavailable, BilledNo
	case status >= 400:
		return BadRequest, BilledNo
	}
	// Another status of success: what it answered may have been billed.
	return BadAnswer, BilledMaybe
}
