package media

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func (h *Server) get(ctx context.Context, path string) int {
	target := mediaPath + "?token=" + h.token + "&path=" + url.QueryEscape(path)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res.Code
}

func TestServeHTTP_AbandonedRequestStopsWaiting(t *testing.T) {
	server, root := newTestServer(t)
	for range cap(server.sem) {
		server.sem <- struct{}{}
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.get(ctx, filepath.Join(root, "Photos", "a.jpg"))
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("an abandoned request still waits for a connection")
		<-server.sem // let it finish
		<-done
	}
}

func TestServeHTTP_AbandonedRequestExtractsNothing(t *testing.T) {
	server, root := newTestServer(t)
	photo := filepath.Join(root, "Photos", "abandoned.cr2")
	writeFile(t, photo)
	var calls atomic.Int32
	server.extractPreview = func(string) ([]byte, bool, error) {
		calls.Add(1)
		return []byte("preview"), true, nil
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// Repeated, because a free slot and a cancelled request are both ready at once.
	for range 20 {
		server.get(ctx, photo)
	}

	if n := calls.Load(); n != 0 {
		t.Errorf("extracted %d previews for abandoned requests", n)
	}
	if len(server.sem) != 0 {
		t.Errorf("%d connections were not given back", len(server.sem))
	}
}

func TestServeHTTP_OneRAWExtractionForConcurrentRequests(t *testing.T) {
	const requests = 5
	server, root := newTestServer(t)
	server.sem = make(chan struct{}, requests)
	photo := filepath.Join(root, "Photos", "shared.cr2")
	writeFile(t, photo)
	// A real JPEG, so that a request which comes late finds it in the cache.
	var preview bytes.Buffer
	if err := jpeg.Encode(&preview, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	release := make(chan struct{})
	server.extractPreview = func(string) ([]byte, bool, error) {
		calls.Add(1)
		<-release
		return preview.Bytes(), true, nil
	}

	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			if code := server.get(t.Context(), photo); code != http.StatusOK {
				t.Errorf("status = %d", code)
			}
		})
	}
	time.Sleep(500 * time.Millisecond) // for all requests to reach the extraction
	close(release)
	wg.Wait()

	if n := calls.Load(); n != 1 {
		t.Errorf("extracted the preview %d times, want once", n)
	}
}

func TestServeHTTP_ConversionPanicBecomesError(t *testing.T) {
	server, root := newTestServer(t)
	server.extractPreview = func(string) ([]byte, bool, error) { panic("broken RAW") }
	server.convertHEIC = func(string, string, bool) error { panic("broken HEIC") }

	for _, name := range []string{"broken.cr2", "broken.heic"} {
		t.Run(name, func(t *testing.T) {
			photo := filepath.Join(root, "Photos", name)
			writeFile(t, photo)
			defer func() {
				if rec := recover(); rec != nil {
					t.Errorf("the panic got through: %v", rec)
				}
			}()
			if code := server.get(t.Context(), photo); code != http.StatusInternalServerError {
				t.Errorf("status = %d", code)
			}
		})
	}
}
