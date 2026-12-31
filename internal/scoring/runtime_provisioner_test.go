package scoring

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"cullsnap/internal/provision"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
	"github.com/stretchr/testify/require"
)

func TestOnnxRuntimeLibName(t *testing.T) {
	name := onnxRuntimeLibName()
	want := map[string]string{"darwin": "libonnxruntime.dylib", "windows": "onnxruntime.dll", "linux": "libonnxruntime.so"}[runtime.GOOS]
	if name != want {
		t.Errorf("expected %s on %s, got %s", want, runtime.GOOS, name)
	}
}

func TestORTBuilds_Pinned(t *testing.T) {
	for platform, build := range ortBuilds {
		b := build.binary()
		if !strings.HasPrefix(b.URL, "https://") || !strings.HasSuffix(b.URL, map[bool]string{false: ".tgz", true: ".zip"}[build.zipped]) {
			t.Errorf("%s: unexpected URL %q", platform, b.URL)
		}
		if sum, err := hex.DecodeString(b.SHA256); err != nil || len(sum) != sha256.Size {
			t.Errorf("%s: %q is not a SHA-256 digest", platform, b.SHA256)
		}
	}
}

// A library that is not the pinned one must be neither returned at startup nor
// reused when provisioning.
func TestONNXRuntime_RejectsUnknownLibrary(t *testing.T) {
	cacheDir := t.TempDir()
	libPath := onnxRuntimeLibPath(cacheDir)
	if err := os.MkdirAll(filepath.Dir(libPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(libPath, []byte("fake lib"), 0o755); err != nil {
		t.Fatal(err)
	}

	if path, err := InstalledONNXRuntime(cacheDir); err == nil {
		t.Errorf("InstalledONNXRuntime returned unverified library %s", path)
	}

	// Cancelled, so that it cannot replace the file with a genuine download.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if path, err := ProvisionONNXRuntime(ctx, cacheDir); err == nil {
		t.Errorf("ProvisionONNXRuntime returned unverified library %s", path)
	}
}

func TestInstalledONNXRuntime_Missing(t *testing.T) {
	if path, err := InstalledONNXRuntime(t.TempDir()); err == nil {
		t.Errorf("InstalledONNXRuntime returned %s, want an error", path)
	}
}

// TestONNXRuntime_RealDownload checks every pin against the published files and
// loads the library for this platform.
func TestONNXRuntime_RealDownload(t *testing.T) {
	if os.Getenv("CULLSNAP_TEST_DOWNLOADS") == "" {
		t.Skip("set CULLSNAP_TEST_DOWNLOADS=1 to test real downloads")
	}
	for platform, build := range ortBuilds {
		t.Run(platform, func(t *testing.T) {
			t.Parallel()
			if err := provision.Ensure(context.Background(), filepath.Join(t.TempDir(), "lib"), build.binary()); err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("load", func(t *testing.T) {
		t.Parallel()
		// Not t.TempDir: a loaded library is not reliably removable.
		cacheDir, err := os.MkdirTemp("", "cullsnap-ort-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(cacheDir) })

		libPath, err := ProvisionONNXRuntime(context.Background(), cacheDir)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := InstalledONNXRuntime(cacheDir); err != nil || got != libPath {
			t.Errorf("InstalledONNXRuntime = %q, %v, want %q", got, err, libPath)
		}
		rt, err := onnxruntime.NewRuntime(libPath, 23)
		if err != nil {
			t.Fatalf("verified library does not load: %v", err)
		}
		if err := rt.Close(); err != nil {
			t.Errorf("failed to close runtime: %v", err)
		}
	})
}

func makeTgz(t *testing.T, headers []tar.Header, contents []string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for i := range headers {
		headers[i].Size = int64(len(contents[i]))
		headers[i].Mode = 0o755
		if err := tw.WriteHeader(&headers[i]); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(contents[i])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestFindInTgz(t *testing.T) {
	const want = "ort/lib/libonnxruntime.so.1"
	tests := []struct {
		name   string
		member tar.Header
		found  bool
	}{
		{"exact path", tar.Header{Name: want, Typeflag: tar.TypeReg}, true},
		{"dot prefix", tar.Header{Name: "./" + want, Typeflag: tar.TypeReg}, true},
		{"other folder", tar.Header{Name: "evil/lib/libonnxruntime.so.1", Typeflag: tar.TypeReg}, false},
		{"link", tar.Header{Name: want, Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := "library"
			if tt.member.Typeflag != tar.TypeReg {
				content = ""
			}
			archive := makeTgz(t, []tar.Header{{Name: "ort/README", Typeflag: tar.TypeReg}, tt.member}, []string{"readme", content})

			r, err := findInTgz(archive, want)
			if !tt.found {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(r)
			if err != nil || string(got) != content {
				t.Errorf("content = %q, %v, want %q", got, err, content)
			}
		})
	}

	if _, err := findInTgz(strings.NewReader("not an archive"), want); err == nil {
		t.Error("expected an error for something that is not an archive")
	}
}

func TestFindInZip(t *testing.T) {
	const want = "ort/lib/onnxruntime.dll"
	tests := []struct {
		name   string
		member string
		mode   fs.FileMode
		found  bool
	}{
		{"exact path", want, 0o644, true},
		{"dot prefix", "./" + want, 0o644, true},
		{"other folder", "evil/lib/onnxruntime.dll", 0o644, false},
		{"link", want, fs.ModeSymlink | 0o777, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			header := &zip.FileHeader{Name: tt.member}
			header.SetMode(tt.mode)
			w, err := zw.CreateHeader(header)
			require.NoError(t, err)
			_, err = w.Write([]byte("library"))
			require.NoError(t, err)
			require.NoError(t, zw.Close())

			r, err := findInZip(&buf, want)
			if !tt.found {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			got, err := io.ReadAll(r)
			require.NoError(t, err)
			require.Equal(t, "library", string(got))
		})
	}

	_, err := findInZip(strings.NewReader("not an archive"), want)
	require.Error(t, err)
}
