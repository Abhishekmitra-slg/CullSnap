package googledrive

import (
	"context"
	"cullsnap/internal/cloudsource"
	"cullsnap/internal/netguard"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func shortStall(t *testing.T) {
	t.Helper()
	original := stallTimeout
	stallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { stallTimeout = original })
}

// stalledServer sends the start of an answer and then nothing.
func stalledServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"files":[`)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	return server
}

func TestStalledList(t *testing.T) {
	shortStall(t)
	client := newTestClient(stalledServer(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := client.ListFolders(ctx, ""); !errors.Is(err, netguard.ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
}

func TestStalledDownload(t *testing.T) {
	shortStall(t)
	client := newTestClient(stalledServer(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := client.DownloadFile(ctx, "id", io.Discard, nil); !errors.Is(err, netguard.ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
}

func TestErrorBodyIsLimited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.Copy(w, strings.NewReader(strings.Repeat("e", 1<<20)))
	}))
	defer server.Close()
	client := newTestClient(server)

	_, listErr := client.ListFolders(t.Context(), "")
	downloadErr := client.DownloadFile(t.Context(), "id", io.Discard, nil)
	for name, err := range map[string]error{"list": listErr, "download": downloadErr} {
		if err == nil || len(err.Error()) > 65*1024 {
			t.Errorf("%s: want an error of at most 64 KB of the body, got %d bytes", name, len(err.Error()))
		}
	}
}

// The library renews an expired token outside of the request that needs it.
func TestStalledTokenRefresh(t *testing.T) {
	shortStall(t)
	server := stalledServer(t)
	p := New(cloudsource.NewTokenStore(t.TempDir()), "id", "secret")
	p.oauthConfig.Endpoint = oauth2.Endpoint{TokenURL: server.URL, AuthStyle: oauth2.AuthStyleInParams}
	p.token = &oauth2.Token{AccessToken: "old", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Hour)}

	client := p.getClient(context.Background())
	client.baseURL = server.URL
	done := make(chan error, 1)
	go func() {
		_, err := client.ListFolders(context.Background(), "")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("want an error")
		}
	case <-time.After(5 * time.Second):
		t.Error("the request still waits for a new token")
	}
}

func TestFailedDownloadLeavesNoFile(t *testing.T) {
	shortStall(t)
	p := New(nil, "", "")
	p.client = newTestClient(stalledServer(t))
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, []byte("earlier copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := p.Download(t.Context(), cloudsource.RemoteMedia{ID: "id", Filename: "photo.jpg"}, path, nil)
	if !errors.Is(err, netguard.ErrStalled) {
		t.Fatalf("error = %v, want ErrStalled", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "earlier copy" {
		t.Errorf("file = %q, %v, want the earlier copy", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("folder holds %v, %v, want only the photo", entries, err)
	}
}

func TestDownloadStoresFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "pixels")
	}))
	defer server.Close()
	p := New(nil, "", "")
	p.client = newTestClient(server)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := p.Download(t.Context(), cloudsource.RemoteMedia{ID: "id", Filename: "photo.jpg"}, path, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "pixels" {
		t.Errorf("file = %q, %v", data, err)
	}
}
