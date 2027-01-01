package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCloudModelName(t *testing.T) {
	for name, want := range map[string]bool{
		"gpt-oss:120b-cloud": true, "qwen3:cloud": true, "Qwen3:CLOUD": true,
		"llava:13b": false, "cloud": false, "word-cloud": false, "someone/word-cloud:7b": false,
	} {
		assert.Equal(t, want, CloudModelName(name), name)
	}
}

func TestCheckRunsHere(t *testing.T) {
	tests := []struct {
		name   string
		model  string
		status int
		body   string
		want   error
		failed bool
	}{
		{name: "a model of this computer", model: "llava", status: 200, body: `{"capabilities":["vision"]}`},
		{name: "a cloud model under another name", model: "mine", status: 200, body: `{"remote_host":"https://ollama.com:443","remote_model":"x"}`, want: ErrRunsElsewhere},
		{name: "a cloud model by its name", model: "x:cloud", status: 200, body: `{}`, want: ErrRunsElsewhere},
		{name: "no such question", model: "llava", status: 404, body: `not found`},
		{name: "something else", model: "llava", status: 200, body: `<html>`},
		{name: "a server in trouble", model: "llava", status: 500, body: `{}`, failed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "/api/show", r.URL.Path)
				assert.JSONEq(t, `{"model":"`+tt.model+`"}`, string(sent))
				assert.Empty(t, r.Header.Get("Authorization"))
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			err := CheckRunsHere(context.Background(), Endpoint{BaseURL: server.URL + "/v1"}, tt.model)
			switch {
			case tt.failed:
				require.Error(t, err)
				assert.NotErrorIs(t, err, ErrRunsElsewhere)
			default:
				assert.ErrorIs(t, err, tt.want)
			}
		})
	}
	assert.NoError(t, CheckRunsHere(context.Background(), Endpoint{BaseURL: "https://ollama.com/v1"}, "x:cloud"),
		"a provider elsewhere is agreed to as such")
}
