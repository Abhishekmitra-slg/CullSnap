package media

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func directives(policy string) map[string]string {
	found := map[string]string{}
	for _, directive := range strings.Split(policy, "; ") {
		name, sources, _ := strings.Cut(directive, " ")
		found[name] = sources
	}
	return found
}

func TestContentSecurityPolicy(t *testing.T) {
	policy := ContentSecurityPolicy("http://127.0.0.1:34567/media?token=secret")
	got := directives(policy)

	assert.NotContains(t, policy, "secret")
	assert.Equal(t, "'none'", got["default-src"])
	assert.Equal(t, "'self' wails:", got["script-src"], "no inline script and no eval")
	assert.Equal(t, "'self' wails: http://127.0.0.1:34567", got["connect-src"])
	assert.Equal(t, "http://127.0.0.1:34567", got["media-src"])
	assert.Contains(t, got["img-src"], "http://127.0.0.1:34567")
}

func TestContentSecurityPolicy_NoMediaServer(t *testing.T) {
	got := directives(ContentSecurityPolicy(""))

	assert.Equal(t, "'none'", got["media-src"])
	assert.Equal(t, "'self' wails:", got["connect-src"])
}

func TestPolicyMiddleware(t *testing.T) {
	handler := PolicyMiddleware("")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, ContentSecurityPolicy(""), response.Header().Get("Content-Security-Policy"))
}
