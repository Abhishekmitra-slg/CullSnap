package scoring

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/netguard"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestModelManager_StalledDownload(t *testing.T) {
	logger.Init(os.DevNull)
	original := modelStallTimeout
	modelStallTimeout = 200 * time.Millisecond
	t.Cleanup(func() { modelStallTimeout = original })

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

	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mm.Register(ModelSpec{Name: "m", Filename: "m.onnx", URL: server.URL, SHA256: strings.Repeat("0", 64)})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := mm.Download(ctx, "m"); !errors.Is(err, netguard.ErrStalled) {
		t.Errorf("error = %v, want ErrStalled", err)
	}
}
