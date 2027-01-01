package llm

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/secrets"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// ErrRunsElsewhere means that a server on the person's computer would pass the
// photos on to another one. Everything said about such a server, that the photos
// stay and that it costs nothing, would be wrong, so its model is not used.
var ErrRunsElsewhere = errors.New("llm: this model does not run on this computer")

// maxShowBytes bounds the description of a model, which holds its licences.
const maxShowBytes = 4 << 20

// CloudModelName reports whether a model's name is one of Ollama's cloud models,
// as in "gpt-oss:120b-cloud" or "qwen3:cloud".
func CloudModelName(model string) bool {
	_, tag, tagged := strings.Cut(strings.ToLower(model), ":")
	return tagged && (tag == "cloud" || strings.HasSuffix(tag, "-cloud"))
}

// CheckRunsHere returns ErrRunsElsewhere if the endpoint counts as local and the
// model runs somewhere else. The name can hide that, as Ollama lets a cloud model
// be copied under any name, so the server is asked about the model too. A server
// that has no such question, which is any but Ollama, answers with an error of
// the request or with something else, and passes.
func CheckRunsHere(ctx context.Context, e Endpoint, model string) error {
	if !e.Local() {
		return nil
	}
	if CloudModelName(model) {
		return ErrRunsElsewhere
	}
	// Ollama's own interface is beside the one that is like OpenAI's. It needs no
	// key, so none is sent.
	e.BaseURL = strings.TrimSuffix(strings.TrimRight(e.BaseURL, "/"), "/v1")
	e.Key = secrets.Key{}
	client, err := NewClient(e)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"model": model})
	if err != nil {
		return err
	}
	reply, err := client.Do(ctx, Call{Method: http.MethodPost, Path: "/api/show", Body: body, Limit: maxShowBytes, Model: model})
	if err != nil {
		var failed *Error
		if errors.As(err, &failed) && failed.Status >= 400 && failed.Status < 500 {
			return nil
		}
		return err
	}
	var shown struct {
		RemoteHost  string `json:"remote_host"`
		RemoteModel string `json:"remote_model"`
	}
	if err := json.Unmarshal(reply.Body, &shown); err != nil {
		if logger.Log != nil {
			logger.Log.Debug("llm: the server did not describe the model", "model", model)
		}
		return nil
	}
	reply.Done(Usage{})
	if shown.RemoteHost != "" || shown.RemoteModel != "" {
		return ErrRunsElsewhere
	}
	return nil
}
