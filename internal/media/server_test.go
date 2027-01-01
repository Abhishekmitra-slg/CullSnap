package media

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "media")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	if err := raw.InitPreviewCache(filepath.Join(dir, "previews")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
}

// newTestServer has one open folder, root/Photos.
func newTestServer(t *testing.T) (server *Server, root string) {
	t.Helper()
	root = t.TempDir()
	server = NewServer(t.Context(), filepath.Join(root, "thumbs"), 2, false)
	writeFile(t, filepath.Join(root, "Photos", "a.jpg"))
	server.AllowDirectory(filepath.Join(root, "Photos"))
	return server, root
}

func (h *Server) status(path string) int {
	req := httptest.NewRequest(http.MethodGet, mediaPath+"?token="+h.token+"&path="+url.QueryEscape(path), nil)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res.Code
}

func TestServeHTTP_OnlyOpenFolders(t *testing.T) {
	server, root := newTestServer(t)
	sep := string(filepath.Separator)
	for _, name := range []string{
		"Photos/trip/..b.MOV", "Photos/notes.txt", "Photos-private/a.jpg", "Private/a.jpg",
		"thumbs/a.jpg", "thumbs/heic/a.jpg", "thumbs-old/a.jpg",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(name)))
	}
	tests := []struct {
		path string
		want int
	}{
		{"Photos/a.jpg", http.StatusOK},
		{"Photos/trip/..b.MOV", http.StatusOK},
		{"Photos/trip/../a.jpg", http.StatusOK},
		{"thumbs/a.jpg", http.StatusOK},
		{"thumbs/heic/a.jpg", http.StatusOK},
		{"Photos-private/a.jpg", http.StatusForbidden},
		{"thumbs-old/a.jpg", http.StatusForbidden},
		{"Private/a.jpg", http.StatusForbidden},
		{"Photos/../Private/a.jpg", http.StatusForbidden},
		{"Photos/trip/../../Private/a.jpg", http.StatusForbidden},
		{"Photos/notes.txt", http.StatusForbidden},
		{"Photos/missing.jpg", http.StatusForbidden},
		{"Photos", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			if got := server.status(root + sep + filepath.FromSlash(tt.path)); got != tt.want {
				t.Errorf("got status %d, want %d", got, tt.want)
			}
		})
	}
	for _, path := range []string{"", "a.jpg", "Photos/a.jpg"} {
		if got := server.status(path); got == http.StatusOK {
			t.Errorf("served the path %q, which is not absolute", path)
		}
	}
}

func TestServeHTTP_Links(t *testing.T) {
	server, root := newTestServer(t)
	photos := filepath.Join(root, "Photos")
	writeFile(t, filepath.Join(root, "Private", "b.jpg"))
	writeFile(t, filepath.Join(root, "Private", "key"))
	link(t, filepath.Join(root, "Private"), filepath.Join(photos, "folder"))
	link(t, filepath.Join(root, "Private", "key"), filepath.Join(photos, "key.jpg"))
	link(t, filepath.Join(root, "Private", "b.jpg"), filepath.Join(photos, "photo.jpg"))
	link(t, "photo.jpg", filepath.Join(photos, "again.jpg"))
	link(t, "key.jpg", filepath.Join(photos, "key-again.jpg"))
	link(t, "loop.jpg", filepath.Join(photos, "loop.jpg"))
	link(t, photos, filepath.Join(root, "Shortcut"))
	writeFile(t, filepath.Join(photos, "trip", "c.jpg"))
	server.AllowDirectory(filepath.Join(root, "Shortcut"))

	tests := []struct {
		name, path string
		want       int
	}{
		{"open folder that is a link", "Shortcut/a.jpg", http.StatusOK},
		{"photo that is a link, as listed by the scanner", "Photos/photo.jpg", http.StatusOK},
		{"photo that leads to another kind of file", "Photos/key.jpg", http.StatusForbidden},
		{"link to a link to a photo", "Photos/again.jpg", http.StatusOK},
		{"link to a link to another kind of file", "Photos/key-again.jpg", http.StatusForbidden},
		{"link to itself", "Photos/loop.jpg", http.StatusForbidden},
		{"folder below an open folder that is a link", "Shortcut/trip/c.jpg", http.StatusOK},
		{"linked folder, which the scanner does not enter", "Photos/folder/b.jpg", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := server.status(filepath.Join(root, filepath.FromSlash(tt.path))); got != tt.want {
				t.Errorf("got status %d, want %d", got, tt.want)
			}
		})
	}
}

// The links lead back through a linked folder, where a file with the expected name would
// hide that the last one leaves for another kind of file.
func TestServeHTTP_LinksThroughLinkedFolder(t *testing.T) {
	server, root := newTestServer(t)
	photos := filepath.Join(root, "Photos")
	writeFile(t, filepath.Join(root, "Private", "key"))
	writeFile(t, filepath.Join(photos, "c.jpg"))
	writeFile(t, filepath.Join(photos, "sub", "inner", "d.jpg"))
	link(t, filepath.Join("sub", "inner"), filepath.Join(photos, "d"))
	link(t, filepath.FromSlash("d/../b.jpg"), filepath.Join(photos, "start.jpg"))
	link(t, "c.jpg", filepath.Join(photos, "sub", "b.jpg"))
	link(t, filepath.Join(root, "Private", "key"), filepath.Join(photos, "sub", "c.jpg"))
	if got := server.status(filepath.Join(photos, "start.jpg")); got == http.StatusOK {
		t.Error("served a file that is not a photo")
	}
}

// Below a linked folder, the system understands ".." differently than the check by name.
// Each kind of photo is opened in its own way.
func TestServeHTTP_ParentOfLinkedFolder(t *testing.T) {
	server, root := newTestServer(t)
	photos := filepath.Join(root, "Photos")
	for _, name := range []string{"b.jpg", "b.heic", "b.dng", "b.mp4"} {
		writeFile(t, filepath.Join(root, "Private", name))
	}
	writeFile(t, filepath.Join(root, "Private", "sub", "c.jpg"))
	link(t, filepath.Join(root, "Private", "sub"), filepath.Join(photos, "folder"))
	sep := string(filepath.Separator)
	for _, name := range []string{"b.jpg", "b.heic", "b.dng", "b.mp4"} {
		if got := server.status(photos + sep + "folder" + sep + ".." + sep + name); got != http.StatusForbidden {
			t.Errorf("%s: got status %d, want %d", name, got, http.StatusForbidden)
		}
	}
	// The photo by this name in the open folder is still served.
	writeFile(t, filepath.Join(photos, "b.jpg"))
	if got := server.status(photos + sep + "folder" + sep + ".." + sep + "b.jpg"); got != http.StatusOK {
		t.Errorf("got status %d, want %d", got, http.StatusOK)
	}
}

// A website in the browser of the user can send requests to a local port. It must not get
// a photo, not even one in an open folder, nor learn whether it exists.
func TestServeHTTP_OnlyForTheApp(t *testing.T) {
	server, root := newTestServer(t)
	photo := url.QueryEscape(filepath.Join(root, "Photos", "a.jpg"))
	missing := url.QueryEscape(filepath.Join(root, "Photos", "missing.jpg"))
	other := NewServer(t.Context(), "", 1, false)
	tests := []struct {
		name, method, url string
		want              int
	}{
		{"the app", http.MethodGet, "?token=" + server.token + "&path=" + photo, http.StatusOK},
		{"no secret", http.MethodGet, "?path=" + photo, http.StatusForbidden},
		{"no secret, missing file", http.MethodGet, "?path=" + missing, http.StatusForbidden},
		{"empty secret", http.MethodGet, "?token=&path=" + photo, http.StatusForbidden},
		{"part of the secret", http.MethodGet, "?token=" + server.token[1:] + "&path=" + photo, http.StatusForbidden},
		{"secret of another start", http.MethodGet, "?token=" + other.token + "&path=" + photo, http.StatusForbidden},
		{"preflight", http.MethodOptions, "?path=" + photo, http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, mediaPath+tt.url, nil)
			req.Header.Set("Origin", "https://example.com")
			res := httptest.NewRecorder()
			server.ServeHTTP(res, req)
			if res.Code != tt.want {
				t.Errorf("got status %d, want %d", res.Code, tt.want)
			}
			for name := range res.Header() {
				if strings.HasPrefix(name, "Access-Control-") {
					t.Errorf("sent the header %s, which can let other pages read the response", name)
				}
			}
		})
	}
}

func TestServeHTTP_BlockedRequestsTakeNoConnection(t *testing.T) {
	server, _ := newTestServer(t)
	for range cap(server.sem) {
		server.sem <- struct{}{} // all in use
	}
	res := httptest.NewRecorder()
	server.ServeHTTP(res, httptest.NewRequest(http.MethodGet, mediaPath, nil))
	if res.Code != http.StatusForbidden {
		t.Errorf("got status %d, want %d", res.Code, http.StatusForbidden)
	}
}

func TestStart_ServesOnlyThisComputer(t *testing.T) {
	// The second one finds the port in use, like a second window of the app.
	for range 2 {
		server, root := newTestServer(t)
		base, err := server.Start()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		if parsed.Hostname() != "127.0.0.1" {
			t.Errorf("got host %q, which can lead to another program", parsed.Hostname())
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			base+"&path="+url.QueryEscape(filepath.Join(root, "Photos", "a.jpg")), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=0-3") // as for videos
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusPartialContent {
			t.Errorf("got status %d, want %d", res.StatusCode, http.StatusPartialContent)
		}

		addrs, err := net.InterfaceAddrs()
		if err != nil {
			t.Fatal(err)
		}
		for _, addr := range addrs {
			ip, ok := addr.(*net.IPNet)
			if !ok || ip.IP.IsLoopback() || ip.IP.To4() == nil {
				continue
			}
			conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", net.JoinHostPort(ip.IP.String(), parsed.Port()))
			if err == nil {
				_ = conn.Close()
				t.Errorf("the server is reachable at %s", ip.IP)
			}
		}
	}
}

// A folder is open where the server would serve what lies in it.
func TestAllowedFolder(t *testing.T) {
	chosen, cache, other := t.TempDir(), t.TempDir(), t.TempDir()
	sub := filepath.Join(chosen, "day", "one")
	require.NoError(t, os.MkdirAll(sub, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(chosen, "photo.jpg"), nil, 0o600))
	server := NewServer(context.Background(), cache, 1, false)
	server.AllowDirectory(chosen)

	assert.True(t, server.AllowedFolder(chosen))
	assert.True(t, server.AllowedFolder(sub+string(filepath.Separator)))
	assert.False(t, server.AllowedFolder(cache), "the person did not open it")
	assert.False(t, server.AllowedFolder(other))
	assert.False(t, server.AllowedFolder(filepath.Dir(chosen)))
	assert.False(t, server.AllowedFolder(filepath.Join(chosen, "gone")))
	assert.False(t, server.AllowedFolder(filepath.Join(chosen, "photo.jpg")))

	if err := os.Symlink(other, filepath.Join(chosen, "link")); err != nil {
		t.Skip("links cannot be made here")
	}
	assert.False(t, server.AllowedFolder(filepath.Join(chosen, "link")), "the scanner does not enter it")
}
