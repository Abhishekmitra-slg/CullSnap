package media

import (
	"bytes"
	"cullsnap/internal/raw"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func jpegBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height)), nil))
	return buf.Bytes()
}

func (h *Server) sized(path, size string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, mediaPath+"?token="+h.token+"&size="+url.QueryEscape(size)+"&path="+url.QueryEscape(path), nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func servedWidth(t *testing.T, res *httptest.ResponseRecorder) int {
	t.Helper()
	require.Equal(t, http.StatusOK, res.Code)
	config, err := jpeg.DecodeConfig(res.Body)
	require.NoError(t, err)
	return config.Width
}

func TestServeSized(t *testing.T) {
	server, root := newTestServer(t)
	photo := filepath.Join(root, "Photos", "big.jpg")
	require.NoError(t, os.WriteFile(photo, jpegBytes(t, 1280, 640), 0o600))

	res := server.sized(photo, "large")
	etag := res.Header().Get("ETag")
	assert.NotEmpty(t, etag)
	assert.Equal(t, "private, no-cache", res.Header().Get("Cache-Control"))
	assert.Equal(t, 640, servedWidth(t, res))
	assert.Equal(t, http.StatusNotModified, server.sized(photo, "large", "If-None-Match", etag).Code)

	// The photo is not larger than this size.
	assert.Equal(t, 1280, servedWidth(t, server.sized(photo, "screen")))

	// Another program replaced the photo.
	require.NoError(t, os.WriteFile(photo, jpegBytes(t, 900, 900), 0o600))
	res = server.sized(photo, "large", "If-None-Match", etag)
	assert.Equal(t, 640, servedWidth(t, res))
}

func TestServeSized_RAWAndHEIC(t *testing.T) {
	server, root := newTestServer(t)
	preview := jpegBytes(t, 1280, 640)
	server.extractPreview = func(string) ([]byte, bool, error) { return preview, true, nil }
	server.convertHEIC = func(_, jpegPath string, _ bool) error { return os.WriteFile(jpegPath, preview, 0o600) }

	for _, name := range []string{"a.cr3", "a.heic"} {
		path := filepath.Join(root, "Photos", name)
		writeFile(t, path)
		assert.Equal(t, 640, servedWidth(t, server.sized(path, "large")), name)
	}
}

func TestServeSized_FallsBackToOriginal(t *testing.T) {
	server, root := newTestServer(t)
	// Not a picture at all, and a video.
	for _, name := range []string{"a.jpg", "clip.mp4"} {
		path := filepath.Join(root, "Photos", name)
		writeFile(t, path)
		res := server.sized(path, "screen")
		assert.Equal(t, http.StatusOK, res.Code, name)
		assert.Equal(t, "content", res.Body.String(), name)
	}
}

func TestServeSized_Checks(t *testing.T) {
	server, root := newTestServer(t)
	private := filepath.Join(root, "Private", "a.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(private), 0o700))
	require.NoError(t, os.WriteFile(private, jpegBytes(t, 1280, 640), 0o600))

	for _, size := range []string{"large", "screen"} {
		assert.Equal(t, http.StatusForbidden, server.sized(private, size).Code, size)
		assert.Equal(t, http.StatusForbidden, server.sized(filepath.Join(root, "Photos", "..", "Private", "a.jpg"), size).Code, size)

		req := httptest.NewRequest(http.MethodGet, mediaPath+"?token=wrong&size="+size+"&path="+url.QueryEscape(filepath.Join(root, "Photos", "a.jpg")), nil)
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		assert.Equal(t, http.StatusForbidden, res.Code, size)
	}
	assert.Equal(t, http.StatusBadRequest, server.sized(filepath.Join(root, "Photos", "a.jpg"), "huge").Code)
	assert.Equal(t, http.StatusBadRequest, server.sized(filepath.Join(root, "Photos", "a.jpg"), "").Code)
	assert.Equal(t, http.StatusBadRequest, server.sized("", "large").Code)
	assert.NoDirExists(t, filepath.Join(root, "thumbs", "large"))
}

func TestServeSized_TakesNoConnectionWhileMaking(t *testing.T) {
	server, root := newTestServer(t) // two connections
	started, release := make(chan struct{}), make(chan struct{})
	preview := jpegBytes(t, 1280, 640)
	server.extractPreview = func(string) ([]byte, bool, error) {
		started <- struct{}{}
		<-release
		return preview, true, nil
	}
	var paths []string
	for _, name := range []string{"a.cr2", "b.cr2"} {
		path := filepath.Join(root, "Photos", name)
		writeFile(t, path)
		paths = append(paths, path)
	}

	results := make(chan int, len(paths))
	for _, path := range paths {
		go func() { results <- server.sized(path, "large").Code }()
	}
	<-started
	<-started
	assert.Equal(t, http.StatusOK, server.status(filepath.Join(root, "Photos", "a.jpg")))
	close(release)
	for range paths {
		assert.Equal(t, http.StatusOK, <-results)
	}
}

func TestServe_PartlyReadRAWIsNotKept(t *testing.T) {
	server, root := newTestServer(t)
	data := jpegBytes(t, 1280, 640)
	extractions := 0
	server.extractPreview = func(string) ([]byte, bool, error) {
		extractions++
		return data, false, nil
	}
	path := filepath.Join(root, "Photos", "partly.cr3")
	writeFile(t, path)

	req := httptest.NewRequest(http.MethodGet, mediaPath+"?token="+server.token+"&path="+url.QueryEscape(path), nil)
	res := httptest.NewRecorder()
	server.ServeHTTP(res, req)
	assert.Equal(t, http.StatusOK, res.Code, "it is still shown")
	assert.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	assert.Empty(t, res.Header().Get("ETag"))
	_, err := raw.GetCachedPreview(path)
	assert.Error(t, err)

	// No smaller copy is made from it either.
	assert.Equal(t, 1280, servedWidth(t, server.sized(path, "large")))
	assert.NoDirExists(t, filepath.Join(root, "thumbs", "large"))
	assert.GreaterOrEqual(t, extractions, 2)
}
