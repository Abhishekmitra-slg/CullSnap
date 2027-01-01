// Package llm asks AI providers, with the person's own key, about pictures: the
// types of a request and its answer, the errors, the one guarded transport, the
// provider profiles and prices, the connection test and the rules for waiting.
// The adapters for the providers' APIs are in packages below this one, and
// llm/providers puts both together.
package llm

import (
	"context"
	"crypto/x509"
	"cullsnap/internal/budget"
	"cullsnap/internal/secrets"
	"encoding/json"
)

// Provider answers one question about pictures at a time. It never retries and
// never spends: callers do both, so that one place decides about money.
type Provider interface {
	// Models returns every model that the provider lists.
	Models(ctx context.Context) ([]Model, error)
	// Complete sends one request. Its error is a *Error if a request was made or
	// refused. Response.Usage is set whenever the provider told it, also next to
	// an error.
	Complete(ctx context.Context, req Request) (Response, error)
}

// Endpoint is where requests go, and with which key.
type Endpoint struct {
	Profile   Profile
	BaseURL   string // checked by CheckBaseURL
	Key       secrets.Key
	PlainHTTP bool // the person allowed http:// to a computer in their network

	// RootCAs replaces the system's trusted certificates if it is not nil. It is
	// for tests against llmtest and is never taken from settings.
	RootCAs *x509.CertPool
}

// Request is one question about pictures.
type Request struct {
	Model     string
	System    string
	Text      string
	Pictures  [][]byte        // JPEG, in the order the text counts them
	Schema    json.RawMessage // of the wanted answer
	Name      string          // of the schema: "photo_score"
	MaxOutput int             // tokens, thinking included
	Dialect   Dialect
}

// AnswerMode says how the form of an answer is asked for.
type AnswerMode string

// The answer modes, best first.
const (
	AnswerSchema AnswerMode = "schema"
	AnswerJSON   AnswerMode = "json"
	AnswerText   AnswerMode = "text"
)

// The names of the field that limits an answer.
const (
	MaxCompletionTokens = "max_completion_tokens"
	MaxTokens           = "max_tokens"
)

// Dialect is how one model at one endpoint wants to be asked. The test finds it.
type Dialect struct {
	Answer    AnswerMode `json:"answer"`
	MaxTokens string     `json:"maxTokens"` // MaxCompletionTokens or MaxTokens
	Effort    string     `json:"effort"`    // "" sends none
}

// Finish says how an answer ended.
type Finish string

// The ways an answer ends.
const (
	FinishDone    Finish = "done"
	FinishLength  Finish = "length"  // cut off at the output limit
	FinishRefused Finish = "refused" // the model would not answer
	FinishInvalid Finish = "invalid" // the provider could not keep to the schema
)

// Response is a provider's answer.
type Response struct {
	Text   string
	Finish Finish
	Usage  Usage
}

// Usage is what the provider says it billed. Known is false if the answer did not
// say. Output includes thinking.
type Usage struct {
	Input, Output int64
	Cost          budget.Money
	HasCost       bool // the provider told the cost itself
	// AtListPrice: the answer says that the profile's surcharge was not billed.
	AtListPrice bool
	Known       bool
}

// Tri is yes, no or unknown.
type Tri int

// The values of a Tri. The zero value is Unknown.
const (
	TriUnknown Tri = iota
	TriYes
	TriNo
)

func (t Tri) String() string {
	switch t {
	case TriYes:
		return "yes"
	case TriNo:
		return "no"
	default:
		return "unknown"
	}
}

// Model is one entry of a provider's list.
type Model struct {
	ID, Name string
	Pictures Tri          // whether it takes pictures
	Price    budget.Price // only some providers tell it
}
