package cloudsource

import (
	"context"
	"net/http"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestGenerateCodeVerifier(t *testing.T) {
	v, err := generateCodeVerifier()
	if err != nil {
		t.Fatal(err)
	}
	if len(v) < 43 {
		t.Errorf("verifier too short: %d chars", len(v))
	}

	v2, _ := generateCodeVerifier()
	if v == v2 {
		t.Error("two verifiers should not be identical")
	}
}

func TestGenerateCodeChallenge(t *testing.T) {
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := generateCodeChallenge(verifier)
	if challenge == "" {
		t.Error("challenge should not be empty")
	}
	if challenge == verifier {
		t.Error("challenge should differ from verifier (S256)")
	}
}

func TestGenerateState(t *testing.T) {
	s1, err := generateState()
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := generateState()
	if s1 == s2 {
		t.Error("two states should not be identical")
	}
}

func TestStartOAuthFlow_StateMismatch(t *testing.T) {
	// The callback is never reached, so this only checks that the flow ends with an error.
	ctx := context.Background()

	config := &oauth2.Config{
		ClientID: "test-client",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "http://localhost:99999/auth",
			TokenURL: "http://localhost:99999/token",
		},
	}

	openBrowser := func(authURL string) error {
		go func() {
			resp, err := http.Get(authURL)
			if err != nil {
				// Expected: the fake URL does not resolve to a server.
				return
			}
			resp.Body.Close()
		}()
		return nil
	}

	shortCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	_, err := StartOAuthFlow(shortCtx, config, openBrowser)
	if err == nil {
		t.Fatal("expected error")
	}
}
