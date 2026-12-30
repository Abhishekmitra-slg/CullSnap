package provision

import (
	"context"
	"cullsnap/internal/netguard"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnsure_StalledDownload(t *testing.T) {
	original := stallTimeout
	stallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { stallTimeout = original })

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "part")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := Ensure(ctx, filepath.Join(t.TempDir(), "tool"), Binary{
		URL:    server.URL,
		SHA256: strings.Repeat("0", 64),
		Unpack: func(archive io.Reader) (io.Reader, error) { return archive, nil },
	})
	if !errors.Is(err, netguard.ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
}
