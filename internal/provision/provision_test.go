package provision

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const genuine = "genuine binary"

func TestMain(m *testing.M) {
	_ = logger.Init(os.DevNull)
	os.Exit(m.Run())
}

func digest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func gzipped(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func gunzip(r io.Reader) (io.Reader, error) { return gzip.NewReader(r) }

// serve returns the URL of a server with a fixed answer and its request count.
func serve(t *testing.T, status int, body []byte) (url string, requests *int) {
	t.Helper()
	requests = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*requests++
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestEnsure_Installs(t *testing.T) {
	tests := []struct {
		name         string
		existing     string // empty means no file
		wantRequests int
	}{
		{"missing", "", 1},
		{"already verified", genuine, 0},
		{"tampered", "malware", 1},
		{"cut short", genuine[:5], 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, requests := serve(t, http.StatusOK, gzipped(t, genuine))
			dir := filepath.Join(t.TempDir(), "bin")
			path := filepath.Join(dir, "tool")
			if tt.existing != "" {
				require.NoError(t, os.MkdirAll(dir, 0o755))
				require.NoError(t, os.WriteFile(path, []byte(tt.existing), 0o755))
			}

			require.NoError(t, Ensure(context.Background(), path, Binary{URL: url, SHA256: digest(genuine), Unpack: gunzip}))

			got, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, genuine, string(got))
			assert.Equal(t, tt.wantRequests, *requests)
			assert.Equal(t, []string{"tool"}, fileNames(t, dir))
			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(installedPerm), info.Mode().Perm())
			}
		})
	}
}

func TestEnsure_RejectsBadDownload(t *testing.T) {
	valid := gzipped(t, genuine)
	tests := []struct {
		name         string
		status       int
		body         []byte
		wantMismatch bool
	}{
		{"tampered", http.StatusOK, gzipped(t, "malware"), true},
		{"extra bytes", http.StatusOK, gzipped(t, genuine+"!"), true},
		{"cut short", http.StatusOK, valid[:len(valid)-6], false},
		{"not an archive", http.StatusOK, []byte("<html>sign in to the hotel wifi</html>"), false},
		{"server error", http.StatusNotFound, valid, false},
	}
	for _, tt := range tests {
		for _, existing := range []string{"", "unverified"} {
			t.Run(tt.name+"/existing="+existing, func(t *testing.T) {
				url, _ := serve(t, tt.status, tt.body)
				dir := t.TempDir()
				path := filepath.Join(dir, "tool")
				want := []string{}
				if existing != "" {
					require.NoError(t, os.WriteFile(path, []byte(existing), 0o755))
					want = []string{"tool"}
				}

				err := Ensure(context.Background(), path, Binary{URL: url, SHA256: digest(genuine), Unpack: gunzip})

				require.Error(t, err)
				if tt.wantMismatch {
					assert.ErrorIs(t, err, ErrChecksumMismatch)
				}
				assert.Equal(t, want, fileNames(t, dir), "nothing from the download may stay behind")
				if existing != "" {
					got, err := os.ReadFile(path)
					require.NoError(t, err)
					assert.Equal(t, existing, string(got))
				}
			})
		}
	}
}

func TestEnsure_RequiresPin(t *testing.T) {
	for _, pin := range []string{"", "PLACEHOLDER", strings.Repeat("a", 63)} {
		url, requests := serve(t, http.StatusOK, gzipped(t, genuine))
		path := filepath.Join(t.TempDir(), "tool")

		require.Error(t, Ensure(context.Background(), path, Binary{URL: url, SHA256: pin, Unpack: gunzip}))
		assert.Zero(t, *requests)
		assert.NoFileExists(t, path)
	}
}

func TestEnsure_Cancelled(t *testing.T) {
	url, _ := serve(t, http.StatusOK, gzipped(t, genuine))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := Ensure(ctx, filepath.Join(t.TempDir(), "tool"), Binary{URL: url, SHA256: digest(genuine), Unpack: gunzip})
	assert.ErrorIs(t, err, context.Canceled)
}

func TestVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	assert.ErrorIs(t, Verify(path, digest(genuine)), os.ErrNotExist)

	require.NoError(t, os.WriteFile(path, []byte(genuine), 0o600))
	assert.NoError(t, Verify(path, digest(genuine)))
	assert.ErrorIs(t, Verify(path, digest("other")), ErrChecksumMismatch)
	assert.ErrorIs(t, Verify(path, ""), ErrChecksumMismatch)
}

func TestEnsure_RemovesOnlyStalePartials(t *testing.T) {
	url, _ := serve(t, http.StatusOK, gzipped(t, genuine))
	dir := t.TempDir()
	old := time.Now().Add(-2 * downloadTimeout)
	for name, modified := range map[string]time.Time{
		".tool.1.partial":    old,
		".tool.2.partial":    time.Now(), // another instance may be writing it
		"model.gguf.partial": old,        // a resumable download of another package
		"other":              old,
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		require.NoError(t, os.Chtimes(path, modified, modified))
	}

	require.NoError(t, Ensure(context.Background(), filepath.Join(dir, "tool"), Binary{URL: url, SHA256: digest(genuine), Unpack: gunzip}))

	assert.Equal(t, []string{".tool.2.partial", "model.gguf.partial", "other", "tool"}, fileNames(t, dir))
}
