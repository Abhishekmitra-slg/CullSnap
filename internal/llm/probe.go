package llm

import (
	"context"
	"cullsnap/internal/logger"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ProbeVersion is the version of the connection test. A stored result of an older
// one asks for a new test.
const ProbeVersion = 1

const (
	probeRequests  = 5
	probeMaxOutput = 4096 // as to describe, so that a model that thinks first fits
	// probePictureTokens is what is held for the drawing before anyone knows what
	// it costs, and what is assumed if the answer does not say.
	probePictureTokens = 4096
	probeMessageTokens = 200
)

// The test's outcomes other than a failed request.
var (
	// ErrCantSee means that the model answered, and wrongly.
	ErrCantSee = errors.New("llm: this model doesn't seem to see pictures")
	// ErrUnreadable means that there was no answer to judge: refused, cut off or
	// not in the form that was asked for.
	ErrUnreadable = errors.New("llm: the model's answer can't be read")
)

// probe.jpg is a drawing of 1024 x 1024, the most expensive shape at its long
// side: a red circle on the left, a blue square on the right.
//
//go:embed probe.jpg
var probePicture []byte

const (
	probeSystem = "You check whether pictures reach you. Answer with JSON only."
	probeText   = "The picture shows one shape on the left and one on the right. " +
		`Answer with this JSON object: {"leftShape": "", "leftColour": "", "rightShape": "", "rightColour": ""}. ` +
		"A shape is circle, square or triangle. A colour is red, green, blue or yellow."
)

var probeSchema = json.RawMessage(`{"type":"object","additionalProperties":false,` +
	`"required":["leftShape","leftColour","rightShape","rightColour"],"properties":{` +
	`"leftShape":{"type":"string","enum":["circle","square","triangle"]},` +
	`"leftColour":{"type":"string","enum":["red","green","blue","yellow"]},` +
	`"rightShape":{"type":"string","enum":["circle","square","triangle"]},` +
	`"rightColour":{"type":"string","enum":["red","green","blue","yellow"]}}}`)

// Probe is what the connection test found out.
type Probe struct {
	Dialect       Dialect `json:"dialect"`
	PictureTokens int64   `json:"pictureTokens"` // an upper bound for one picture
	Seconds       float64 `json:"seconds"`
	Model         string  `json:"model"`
	Version       int     `json:"version"`
}

// Reservation is money held for one request of the test. Exactly one method is
// called.
type Reservation interface {
	Settle(Usage) error // the provider told what it billed
	Release() error     // certainly not billed
	Keep() error        // may have been billed
}

// Reserver holds the worst case of one request, or says why it can't be sent.
type Reserver func(ctx context.Context, maxInput, maxOutput int64) (Reservation, error)

// Test finds out whether the key works, the model sees pictures and how it wants
// to be asked. The picture it sends is a drawing, never a photo. A failed
// request is returned as its *Error.
func Test(ctx context.Context, p Provider, model string, start Dialect, reserve Reserver) (Probe, error) {
	if err := checkKey(ctx, p); err != nil {
		return Probe{}, err
	}
	d := start
	if d.Answer == "" {
		d.Answer = AnswerSchema
	}
	if d.MaxTokens == "" {
		d.MaxTokens = MaxCompletionTokens
	}
	swapped := false
	maxInput := int64(probePictureTokens + len(probeSystem) + len(probeText) + len(probeSchema) + 2*probeMessageTokens)

	for attempt := 1; ; attempt++ {
		held, err := reserve(ctx, maxInput, probeMaxOutput)
		if err != nil {
			return Probe{}, err
		}
		began := time.Now()
		resp, err := p.Complete(ctx, Request{
			Model: model, System: probeSystem, Text: probeText, Pictures: [][]byte{probePicture},
			Schema: probeSchema, Name: "shape_check", MaxOutput: probeMaxOutput, Dialect: d,
		})
		took := time.Since(began)
		end(held, resp.Usage, err)

		if err == nil {
			if err := judge(resp); err != nil {
				return Probe{}, err
			}
			tokens := int64(probePictureTokens)
			if resp.Usage.Known {
				tokens = resp.Usage.Input
			}
			return Probe{Dialect: d, PictureTokens: tokens, Seconds: took.Seconds(), Model: model, Version: ProbeVersion}, nil
		}

		var failed *Error
		if !errors.As(err, &failed) || failed.Kind != BadRequest || attempt >= probeRequests {
			return Probe{}, err
		}
		next, ok := otherDialect(d, DialectField(failed.Param), &swapped)
		if !ok {
			return Probe{}, err
		}
		if logger.Log != nil {
			logger.Log.Debug("llm: asking in another way", "model", model, "answer", next.Answer,
				"maxTokens", next.MaxTokens, "effort", next.Effort)
		}
		d = next
	}
}

// checkKey asks for the model list, which proves the key without cost.
func checkKey(ctx context.Context, p Provider) error {
	_, err := p.Models(ctx)
	var failed *Error
	if !errors.As(err, &failed) {
		return err
	}
	switch failed.Kind {
	case NoModel: // some servers have no list
		return nil
	case BadRequest: // how Gemini refuses a key
		refused := *failed
		refused.Kind = Auth
		return &refused
	}
	return err
}

// end settles what was held for a request of the test.
func end(held Reservation, usage Usage, err error) {
	var failed *Error
	var ended error
	switch {
	case usage.Known:
		ended = held.Settle(usage)
	case errors.As(err, &failed) && failed.Billed == BilledNo:
		ended = held.Release()
	default:
		ended = held.Keep()
	}
	// The hold then stays and counts in full.
	if ended != nil && logger.Log != nil {
		logger.Log.Warn("llm: failed to record the use of a test", "error", ended)
	}
}

// otherDialect changes one thing: the field that the error names, else the next
// of effort, token field and answer mode.
func otherDialect(d Dialect, named string, swapped *bool) (Dialect, bool) {
	swap := func() Dialect {
		*swapped = true
		if d.MaxTokens == MaxTokens {
			d.MaxTokens = MaxCompletionTokens
		} else {
			d.MaxTokens = MaxTokens
		}
		return d
	}
	weaker := func() (Dialect, bool) {
		switch d.Answer {
		case AnswerSchema:
			d.Answer = AnswerJSON
		case AnswerJSON:
			d.Answer = AnswerText
		default:
			return d, false
		}
		return d, true
	}
	switch {
	case named == FieldTokens:
		return swap(), true
	case named == FieldAnswer && d.Answer != AnswerText:
		return weaker()
	case d.Effort != "":
		d.Effort = ""
		return d, true
	case !*swapped:
		return swap(), true
	}
	return weaker()
}

// judge checks that the answer names what the drawing shows.
func judge(resp Response) error {
	if resp.Finish != FinishDone {
		return fmt.Errorf("%w: it ended as %q", ErrUnreadable, resp.Finish)
	}
	var answer struct {
		LeftShape, LeftColour, RightShape, RightColour string
	}
	// Without a schema, models often wrap the object in words or a code block.
	start := strings.IndexByte(resp.Text, '{')
	if start < 0 || json.NewDecoder(strings.NewReader(resp.Text[start:])).Decode(&answer) != nil {
		return ErrUnreadable
	}
	if answer.LeftShape == "" || answer.RightShape == "" {
		return ErrUnreadable
	}
	if !strings.EqualFold(answer.LeftShape, "circle") || !strings.EqualFold(answer.LeftColour, "red") ||
		!strings.EqualFold(answer.RightShape, "square") || !strings.EqualFold(answer.RightColour, "blue") {
		return ErrCantSee
	}
	return nil
}
