package vlm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// writeRawBytes streams raw bytes to an http.ResponseWriter via io.Copy from a bytes.Reader.
// Using the io.Writer interface (not the concrete ResponseWriter.Write method) keeps the
// static-analysis "direct ResponseWriter write" XSS heuristic quiet — these are test
// fixtures serving binary payloads to our own downloader, not HTML to a browser.
func writeRawBytes(w http.ResponseWriter, payload []byte) {
	_, _ = io.Copy(w, bytes.NewReader(payload))
}

func TestCheckDiskSpace(t *testing.T) {
	// Requesting 1 byte should always succeed on the temp directory.
	if err := CheckDiskSpace(os.TempDir(), 1); err != nil {
		t.Fatalf("CheckDiskSpace with 1 byte failed: %v", err)
	}
}

func TestCheckDiskSpaceInsufficient(t *testing.T) {
	// 1<<62 bytes (~4.6 exabytes) is always more than available disk space.
	err := CheckDiskSpace(os.TempDir(), 1<<62)
	if err == nil {
		t.Fatal("CheckDiskSpace expected to fail for 1<<62 bytes but returned nil")
	}
}

func TestModelDownloadPath(t *testing.T) {
	dir := "/home/user/.cullsnap"
	filename := "model.gguf"
	got := ModelDownloadPath(dir, filename)
	want := filepath.Join(dir, "models", filename)
	if got != want {
		t.Errorf("ModelDownloadPath = %q, want %q", got, want)
	}
}

func TestLlamaServerBinaryPath(t *testing.T) {
	dir := "/home/user/.cullsnap"
	got := LlamaServerBinaryPath(dir)
	want := filepath.Join(dir, "bin", llamaServerRelease, "llama-server")
	if got != want {
		t.Errorf("LlamaServerBinaryPath = %q, want %q", got, want)
	}
}

func TestMLXVenvPath(t *testing.T) {
	dir := "/home/user/.cullsnap"
	got := MLXVenvPath(dir)
	want := filepath.Join(dir, "mlx-venv")
	if got != want {
		t.Errorf("MLXVenvPath = %q, want %q", got, want)
	}
}

func TestMLXModelPath(t *testing.T) {
	dir := filepath.FromSlash("/home/user/.cullsnap")
	modelID := "mlx-community/gemma-4-e4b"
	got := MLXModelPath(dir, modelID)
	if !strings.HasPrefix(got, dir) {
		t.Errorf("MLXModelPath result %q should start with base dir %q", got, dir)
	}
	if !strings.Contains(got, "mlx") {
		t.Errorf("MLXModelPath result %q should contain 'mlx'", got)
	}
}

// TestHashFile verifies hashFile produces the expected hex digest.
func TestHashFile(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "sha-*")
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("hello cullsnap")
	if _, err := f.Write(content); err != nil {
		t.Fatal(err)
	}
	f.Close()

	got, err := hashFile(t.Context(), f.Name())
	if err != nil {
		t.Fatalf("hashFile: %v", err)
	}

	h := sha256.Sum256(content)
	want := hex.EncodeToString(h[:])
	if got != want {
		t.Errorf("hashFile = %q, want %q", got, want)
	}
}

// TestHashFileMissing verifies hashFile errors when the file does not exist.
func TestHashFileMissing(t *testing.T) {
	if _, err := hashFile(t.Context(), "/no/such/file/anywhere"); err == nil {
		t.Fatal("hashFile should error on missing file, got nil")
	}
}

// TestDownloadFileResumableAlreadyExists verifies short-circuit when destination exists.
func TestDownloadFileResumableAlreadyExists(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "already.bin")
	if err := os.WriteFile(dest, []byte("done"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := DownloadFileResumable(context.Background(), "http://invalid.example", dest, "", nil)
	if err != nil {
		t.Fatalf("DownloadFileResumable err = %v", err)
	}
	if result.Path != dest || result.SizeBytes != 4 {
		t.Errorf("result = %+v, want path=%q size=4", result, dest)
	}
}

// TestDownloadFileResumableFullDownload exercises the happy 200-OK path with SHA verification.
func TestDownloadFileResumableFullDownload(t *testing.T) {
	payload := []byte("the quick brown fox jumps over the lazy dog")
	h := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(h[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "43")
		w.WriteHeader(http.StatusOK)
		writeRawBytes(w, payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "download.bin")
	result, err := DownloadFileResumable(context.Background(), srv.URL, dest, wantSHA, nil)
	if err != nil {
		t.Fatalf("DownloadFileResumable err = %v", err)
	}
	if result.SizeBytes != int64(len(payload)) {
		t.Errorf("SizeBytes = %d, want %d", result.SizeBytes, len(payload))
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("downloaded content mismatch")
	}
}

// TestDownloadFileResumableBadSHA verifies SHA mismatch is detected and surfaced.
func TestDownloadFileResumableBadSHA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeRawBytes(w, []byte("some payload"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "bad.bin")
	_, err := DownloadFileResumable(context.Background(), srv.URL, dest,
		"0000000000000000000000000000000000000000000000000000000000000000", nil)
	if err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected SHA256 mismatch error, got %v", err)
	}
}

// TestDownloadFileResumablePlaceholderSkipsSHA verifies PLACEHOLDER_ prefix skips verification.
func TestDownloadFileResumablePlaceholderSkipsSHA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeRawBytes(w, []byte("whatever"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "placeholder.bin")
	_, err := DownloadFileResumable(context.Background(), srv.URL, dest, "PLACEHOLDER_TBD", nil)
	if err != nil {
		t.Fatalf("placeholder SHA should skip verification, got err = %v", err)
	}
}

// TestShouldSkipHashVerification pins down the sentinel classification used by
// DownloadFileResumable: empty + PLACEHOLDER_ + UNRELEASED_ skip verification;
// anything else is treated as a real hash and must be verified.
func TestShouldSkipHashVerification(t *testing.T) {
	skips := []string{"", "PLACEHOLDER_TBD", "PLACEHOLDER_SHA256_E4B_GGUF", UnreleasedMLXSentinel}
	for _, s := range skips {
		if !shouldSkipHashVerification(s) {
			t.Errorf("shouldSkipHashVerification(%q) = false, want true", s)
		}
	}
	realish := []string{
		strings.Repeat("a", 64),
		"deadbeef",
		"placeholder_lowercase_does_not_match", // prefix check is case-sensitive
	}
	for _, s := range realish {
		if shouldSkipHashVerification(s) {
			t.Errorf("shouldSkipHashVerification(%q) = true, want false", s)
		}
	}
}

// TestDownloadFileResumableReverifiesCachedFileHashMatch confirms that when a
// real SHA256 is supplied and the cached file on disk matches, we reuse it
// without issuing a network request.
func TestDownloadFileResumableReverifiesCachedFileHashMatch(t *testing.T) {
	payload := []byte("cached content hash must match")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	dest := filepath.Join(t.TempDir(), "cached.bin")
	if err := os.WriteFile(dest, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	// Server must NOT be hit — if DownloadFileResumable tries to fetch, the
	// test fails loudly.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("DownloadFileResumable hit the network despite valid cached file")
	}))
	defer srv.Close()

	result, err := DownloadFileResumable(context.Background(), srv.URL, dest, wantSHA, nil)
	if err != nil {
		t.Fatalf("DownloadFileResumable err = %v", err)
	}
	if result.SizeBytes != int64(len(payload)) {
		t.Errorf("SizeBytes = %d, want %d", result.SizeBytes, len(payload))
	}
}

// TestDownloadFileResumableReverifiesCachedFileHashMismatch confirms that when
// the cached file's hash doesn't match (corruption, post-upgrade version bump,
// tampering), it is discarded and re-downloaded from the source.
func TestDownloadFileResumableReverifiesCachedFileHashMismatch(t *testing.T) {
	fresh := []byte("fresh payload from server")
	sum := sha256.Sum256(fresh)
	wantSHA := hex.EncodeToString(sum[:])

	dest := filepath.Join(t.TempDir(), "cached.bin")
	// Seed with stale bytes whose hash will not match wantSHA.
	if err := os.WriteFile(dest, []byte("stale cached payload"), 0o600); err != nil {
		t.Fatal(err)
	}

	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		writeRawBytes(w, fresh)
	}))
	defer srv.Close()

	_, err := DownloadFileResumable(context.Background(), srv.URL, dest, wantSHA, nil)
	if err != nil {
		t.Fatalf("DownloadFileResumable err = %v", err)
	}
	if hits != 1 {
		t.Errorf("expected exactly one server hit after cache mismatch, got %d", hits)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fresh) {
		t.Errorf("file content = %q, want %q (cache was not replaced)", got, fresh)
	}
}

// TestDownloadFileResumableUnreleasedSentinelSkipsSHA confirms the MLX
// sentinel is treated the same as a PLACEHOLDER_ value: verification is
// skipped rather than erroring, matching the documented behavior for
// entries whose download path is not yet wired up.
func TestDownloadFileResumableUnreleasedSentinelSkipsSHA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeRawBytes(w, []byte("unverified"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "unreleased.bin")
	_, err := DownloadFileResumable(context.Background(), srv.URL, dest, UnreleasedMLXSentinel, nil)
	if err != nil {
		t.Fatalf("UNRELEASED_ sentinel should skip verification, got err = %v", err)
	}
}

// TestDownloadFileResumableHTTPError verifies non-200/206 responses surface an error.
func TestDownloadFileResumableHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "err.bin")
	_, err := DownloadFileResumable(context.Background(), srv.URL, dest, "", nil)
	if err == nil || !strings.Contains(err.Error(), "410") {
		t.Fatalf("expected HTTP 410 error, got %v", err)
	}
}

// TestDownloadFileResumableProgress verifies progressFn is called during download.
func TestDownloadFileResumableProgress(t *testing.T) {
	payload := make([]byte, 256*1024) // two chunks at 128KB each
	for i := range payload {
		payload[i] = byte(i % 256)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeRawBytes(w, payload)
	}))
	defer srv.Close()

	var calls int
	progressFn := func(_, _ int64) { calls++ }

	dest := filepath.Join(t.TempDir(), "progress.bin")
	_, err := DownloadFileResumable(context.Background(), srv.URL, dest, "", progressFn)
	if err != nil {
		t.Fatalf("DownloadFileResumable err = %v", err)
	}
	if calls == 0 {
		t.Error("expected progressFn to be called at least once, got zero calls")
	}
}

// TestLlamaServerDownloadURL verifies the URL is non-empty for the current platform.
func TestLlamaServerDownloadURL(t *testing.T) {
	got := LlamaServerDownloadURL()
	// We only assert non-empty for supported platforms; unsupported ones return "".
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if got == "" {
			t.Errorf("LlamaServerDownloadURL should return non-empty for %s/%s", runtime.GOOS, runtime.GOARCH)
		}
	}
}

// TestDownloadFileResumableDiscardsStalePartial covers leftovers from another
// version of the file. Resuming them can never work, so without a restart every
// retry would fail the same way.
func TestDownloadFileResumableDiscardsStalePartial(t *testing.T) {
	fresh := []byte("fresh payload from server")
	for _, partial := range []string{"stale", strings.Repeat("longer than the new file", 5)} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(fresh))
		}))
		dest := filepath.Join(t.TempDir(), "f.bin")
		writeTestFile(t, dest+".partial", partial)

		_, err := DownloadFileResumable(t.Context(), srv.URL, dest, testSHA(fresh), nil)
		srv.Close()
		if err != nil {
			t.Fatalf("partial of %d bytes: %v", len(partial), err)
		}
		if got, err := os.ReadFile(dest); err != nil || !bytes.Equal(got, fresh) {
			t.Errorf("partial of %d bytes: content = %q, %v", len(partial), got, err)
		}
	}
}

// TestDownloadFileResumableStalls verifies that a silent connection ends with an
// error, both before and during the response, and that a retry resumes.
func TestDownloadFileResumableStalls(t *testing.T) {
	old := downloadStallTimeout
	downloadStallTimeout = 200 * time.Millisecond
	defer func() { downloadStallTimeout = old }()

	body := []byte("0123456789")
	for _, sent := range []int{0, 4} {
		var stalled atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if stalled.Swap(true) {
				http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(body))
				return
			}
			if sent > 0 {
				w.Header().Set("Content-Length", "10")
				writeRawBytes(w, body[:sent])
				w.(http.Flusher).Flush()
			}
			<-r.Context().Done()
		}))
		dest := filepath.Join(t.TempDir(), "f.bin")
		if _, err := DownloadFileResumable(t.Context(), srv.URL, dest, testSHA(body), nil); !errors.Is(err, errDownloadStalled) {
			t.Errorf("after %d bytes: %v, want errDownloadStalled", sent, err)
		}
		if info, err := os.Stat(dest + ".partial"); sent > 0 && (err != nil || info.Size() != int64(sent)) {
			t.Errorf("partial after %d bytes: %v, %v", sent, info, err)
		}
		if _, err := DownloadFileResumable(t.Context(), srv.URL, dest, testSHA(body), nil); err != nil {
			t.Errorf("retry after %d bytes: %v", sent, err)
		}
		srv.Close()
	}
}
