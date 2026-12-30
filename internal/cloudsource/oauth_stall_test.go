package cloudsource

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// callbackURL is what the browser would be sent to after the user agreed.
func callbackURL(t *testing.T, authURL string) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	return q.Get("redirect_uri") + "?code=c&state=" + url.QueryEscape(q.Get("state"))
}

func visit(client *http.Client, target string) error {
	resp, err := client.Get(target)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

func testConfig(tokenURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID: "id",
		Endpoint: oauth2.Endpoint{AuthURL: "http://127.0.0.1:1/auth", TokenURL: tokenURL, AuthStyle: oauth2.AuthStyleInParams},
	}
}

func tokenServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"a","token_type":"Bearer"}`)
	}))
	t.Cleanup(server.Close)
	return server
}

// runFlow fails the test if the sign-in does not come to an end.
func runFlow(t *testing.T, config *oauth2.Config, limit time.Duration, openBrowser func(string) error) error {
	t.Helper()
	logger.Init(os.DevNull)
	done := make(chan error, 1)
	go func() {
		_, err := StartOAuthFlow(context.Background(), config, openBrowser)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(limit):
		t.Fatalf("sign-in did not end within %v", limit)
		return nil
	}
}

func TestStartOAuthFlow_RepeatedCallback(t *testing.T) {
	err := runFlow(t, testConfig(tokenServer(t).URL), 10*time.Second, func(authURL string) error {
		target := callbackURL(t, authURL)
		client := &http.Client{Timeout: 30 * time.Second}
		if err := visit(client, target); err != nil {
			return err
		}
		// The user reloads the page twice before the app looks at the first answer.
		for range 2 {
			go func() { _ = visit(client, target) }()
		}
		time.Sleep(300 * time.Millisecond)
		return nil
	})
	if err != nil {
		t.Errorf("sign-in failed: %v", err)
	}
}

func TestStartOAuthFlow_IdleConnectionDoesNotDelay(t *testing.T) {
	var idle net.Conn
	t.Cleanup(func() {
		if idle != nil {
			_ = idle.Close()
		}
	})
	err := runFlow(t, testConfig(tokenServer(t).URL), 4*time.Second, func(authURL string) error {
		target := callbackURL(t, authURL)
		u, err := url.Parse(target)
		if err != nil {
			return err
		}
		// Browsers open spare connections that they may never use.
		if idle, err = net.Dial("tcp", u.Host); err != nil {
			return err
		}
		return visit(http.DefaultClient, target)
	})
	if err != nil {
		t.Errorf("sign-in failed: %v", err)
	}
}

func TestStartOAuthFlow_BrowserFailureStopsServer(t *testing.T) {
	client := &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
	var target string
	err := runFlow(t, testConfig("http://127.0.0.1:1/token"), 10*time.Second, func(authURL string) error {
		target = callbackURL(t, authURL)
		// Leaves a connection open, which outlives the listener.
		if err := visit(client, target); err != nil {
			return err
		}
		return errors.New("no browser")
	})
	if err == nil {
		t.Fatal("want an error")
	}
	// Any path will do to see whether the server is still there.
	if err := visit(client, strings.Replace(target, "/oauth/callback", "/other", 1)); err == nil {
		t.Error("the callback server still answers")
	}
}

func TestStartOAuthFlow_StalledExchange(t *testing.T) {
	original := exchangeTimeout
	exchangeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { exchangeTimeout = original })
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	err := runFlow(t, testConfig(server.URL), 5*time.Second, func(authURL string) error {
		return visit(http.DefaultClient, callbackURL(t, authURL))
	})
	if err == nil {
		t.Error("want an error")
	}
}
