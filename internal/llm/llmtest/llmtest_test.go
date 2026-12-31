package llmtest_test

import (
	"crypto/tls"
	"cullsnap/internal/llm/llmtest"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The fake echoes the key, records requests and keeps its queue in order.
func TestServer(t *testing.T) {
	s := llmtest.New(t)
	s.Script(llmtest.Error(401, "c", ""), llmtest.Delay(time.Millisecond, llmtest.Answer("later")))
	client := &http.Client{Transport: &http.Transport{}}
	client.Transport.(*http.Transport).TLSClientConfig = tlsFor(s)

	for _, want := range []string{"provided: sk-echo", "later", `"content":"{}"`} {
		req, err := http.NewRequest(http.MethodPost, s.URL+"/chat/completions", http.NoBody)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer sk-echo")
		resp, err := client.Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Contains(t, string(body), want)
	}
	assert.Equal(t, 3, s.Count())
	assert.Equal(t, "sk-echo", llmtest.Key(s.Requests()[0].Header))
}

func tlsFor(s *llmtest.Server) *tls.Config {
	return &tls.Config{RootCAs: s.RootCAs(), MinVersion: tls.VersionTLS12}
}
