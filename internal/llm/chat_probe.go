package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrNoTools means that the model, or its endpoint, does not use tools, so it
// can't be an assistant.
var ErrNoTools = errors.New("llm: this model doesn't use tools")

const (
	toolProbeSystem = "You check whether tools reach you. Use the tool when asked to."
	toolProbeText   = "Call the tool show_picture. Then answer with this JSON object about the picture it returns: " +
		`{"leftShape": "", "leftColour": "", "rightShape": "", "rightColour": ""}. ` +
		"A shape is circle, square or triangle. A colour is red, green, blue or yellow."
)

var toolProbeTool = ToolSpec{
	Name:        "show_picture",
	Description: "Returns the picture to look at.",
	Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
}

// ToolProbe is what the test of tools found out.
type ToolProbe struct {
	// Dialect is how to ask with tools, which can differ from how to ask without.
	Dialect Dialect `json:"dialect"`
	// PictureTokens is an upper bound for one picture that a tool returns.
	PictureTokens int64   `json:"pictureTokens"`
	Seconds       float64 `json:"seconds"`
	Model         string  `json:"model"`
	Version       int     `json:"version"`
}

// ToolProbeVersion is the version of the test of tools.
const ToolProbeVersion = 1

// TestTools finds out whether the model calls a tool and sees the picture that
// the tool returns, which an assistant needs. It is the step after Test, which
// found d. If the first request is refused and toolEffort, of the profile, is
// another effort than d's, that one is tried once. The picture is a drawing,
// never a photo. A failed request is returned as its *Error; a refused one also
// is ErrNoTools, because the same model answered when asked without tools.
func TestTools(
	ctx context.Context, c Chatter, model string, d Dialect, toolEffort string, reserve Reserver,
) (ToolProbe, error) {
	began := time.Now()
	req := ChatRequest{
		Model: model, System: toolProbeSystem, Tools: []ToolSpec{toolProbeTool},
		Messages:  []Message{{Role: RoleUser, Text: toolProbeText}},
		MaxOutput: probeMaxOutput, Dialect: d,
	}
	text := len(toolProbeSystem) + len(toolProbeText) + len(toolProbeTool.Schema) + len(toolProbeTool.Description)

	first, err := askOnce(ctx, c, req, int64(text+2*probeMessageTokens), reserve)
	if errors.Is(err, ErrNoTools) && toolEffort != "" && req.Dialect.Effort != toolEffort {
		req.Dialect.Effort = toolEffort
		first, err = askOnce(ctx, c, req, int64(text+2*probeMessageTokens), reserve)
	}
	if err != nil {
		return ToolProbe{}, err
	}
	if first.Finish != FinishTools || len(first.Calls) == 0 || first.Calls[0].Refused != "" {
		return ToolProbe{}, ErrNoTools
	}
	req.Messages = append(req.Messages, Message{
		Role: RoleAssistant, Text: first.Text, Calls: first.Calls, Extra: first.Extra,
	})
	// Every call needs a result; the picture comes with the first.
	pictures := [][]byte{probePicture}
	for _, call := range first.Calls {
		req.Messages = append(req.Messages, Message{Role: RoleTool, CallID: call.ID, Text: "Here it is.", Pictures: pictures})
		pictures = nil
	}
	before := first.Usage.Input + first.Usage.Output
	if !first.Usage.Known {
		before = probeMaxOutput
	}
	before += int64(len(first.Extra))
	bound := probePictureTokens + before + int64(text+4*probeMessageTokens)
	second, err := askOnce(ctx, c, req, bound, reserve)
	if err != nil {
		return ToolProbe{}, err
	}
	finish := second.Finish
	if finish == FinishTools {
		finish = FinishDone // it called again and may still have answered
	}
	if err := judge(Response{Text: second.Text, Finish: finish}); err != nil {
		return ToolProbe{}, err
	}
	tokens := int64(probePictureTokens)
	if first.Usage.Known && second.Usage.Known && second.Usage.Input > first.Usage.Input {
		tokens = second.Usage.Input - first.Usage.Input
	}
	return ToolProbe{
		Dialect: req.Dialect, PictureTokens: tokens, Seconds: time.Since(began).Seconds(), Model: model, Version: ToolProbeVersion,
	}, nil
}

// askOnce holds the money for one request of the test, sends it and settles.
func askOnce(ctx context.Context, c Chatter, req ChatRequest, maxInput int64, reserve Reserver) (ChatResponse, error) {
	held, err := reserve(ctx, maxInput, int64(req.MaxOutput))
	if err != nil {
		return ChatResponse{}, err
	}
	resp, err := c.Chat(ctx, req)
	end(held, resp.Usage, err)
	var failed *Error
	// OpenRouter says "no such model" (404) when a model has no endpoint with
	// tools. The other codes are about the moment, not about tools.
	if errors.As(err, &failed) && (failed.Kind == BadRequest || failed.Kind == NoModel) &&
		failed.Status != http.StatusRequestTimeout && failed.Status != http.StatusConflict &&
		failed.Status != http.StatusTooEarly {
		return resp, fmt.Errorf("%w: %w", ErrNoTools, failed)
	}
	return resp, err
}
