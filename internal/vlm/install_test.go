package vlm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func testSHA(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// testInstall serves an engine and a two-file model from a local server.
func testInstall(t *testing.T) (ModelEntry, engineRelease, *atomic.Int32) {
	t.Helper()
	files := map[string][]byte{
		"/engine":    buildTarGz(t, engineMembers()),
		"/model":     []byte("model weights"),
		"/projector": []byte("image encoder"),
	}
	hits := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeRawBytes(w, files[r.URL.Path])
	}))
	t.Cleanup(srv.Close)

	file := func(path, name string) ModelFile {
		body := files[path]
		return ModelFile{URL: srv.URL + path, SHA256: testSHA(body), SizeBytes: int64(len(body)), Filename: name}
	}
	main := file("/model", "m.gguf")
	entry := ModelEntry{
		Name: "test", Backend: "llamacpp", Available: true,
		URL: main.URL, SHA256: main.SHA256, SizeBytes: main.SizeBytes, Filename: main.Filename,
		Projector: file("/projector", "p.gguf"),
	}
	engine := engineRelease{url: srv.URL + "/engine", sha256: testSHA(files["/engine"]), files: installedDigest(t, files["/engine"])}
	return entry, engine, hits
}

// installedDigest returns the engineDigest of an archive once it is installed.
func installedDigest(t *testing.T, archive []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.tar.gz")
	writeTestFile(t, path, string(archive))
	if _, err := ExtractLlamaServer(path, filepath.Join(dir, "engine")); err != nil {
		t.Fatal(err)
	}
	digest, err := engineDigest(t.Context(), filepath.Join(dir, "engine"))
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestInstall(t *testing.T) {
	entry, engine, hits := testInstall(t)
	home := filepath.Join(t.TempDir(), "new")
	writeTestFile(t, filepath.Join(home, "bin", "llama-server"), "old engine")

	var last InstallProgress
	progress := func(p InstallProgress) {
		if p.Stage == last.Stage && p.Downloaded < last.Downloaded {
			t.Errorf("progress went backwards: %+v after %+v", p, last)
		}
		last = p
	}
	if err := install(t.Context(), home, entry, engine, progress); err != nil {
		t.Fatalf("install: %v", err)
	}
	total := entry.SizeBytes + entry.Projector.SizeBytes
	if last != (InstallProgress{Stage: "model", Downloaded: total, Total: total}) {
		t.Errorf("last progress = %+v, want the whole model", last)
	}
	if err := checkModelFiles(home, entry); err != nil {
		t.Errorf("installed model is not usable: %v", err)
	}
	if got := dirNames(t, filepath.Join(home, "bin")); got != llamaServerRelease {
		t.Errorf("bin folder = %q, want only %q", got, llamaServerRelease)
	}

	hits.Store(0)
	last = InstallProgress{}
	if err := install(t.Context(), home, entry, engine, progress); err != nil {
		t.Fatalf("second install: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("second install downloaded %d files again", n)
	}

	// Setting up again repairs files that changed, and only those.
	writeTestFile(t, LlamaServerBinaryPath(home), "changed program")
	writeTestFile(t, ModelDownloadPath(home, entry.Filename), "changed model")
	last = InstallProgress{}
	if err := install(t.Context(), home, entry, engine, progress); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if n := hits.Load(); n != 2 {
		t.Errorf("repair downloaded %d files, want the engine and the model", n)
	}
	if err := verifyEngine(t.Context(), LlamaServerDir(home), engine.files); err != nil {
		t.Errorf("engine after repair: %v", err)
	}
	if err := verifyModels(t.Context(), home, entry.Files(), nil); err != nil {
		t.Errorf("model after repair: %v", err)
	}
}

func TestInstallRejects(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ModelEntry, *engineRelease)
	}{
		{"wrong engine hash", func(_ *ModelEntry, e *engineRelease) { e.sha256 = testSHA([]byte("other")) }},
		{"wrong projector hash", func(m *ModelEntry, _ *engineRelease) { m.Projector.SHA256 = testSHA([]byte("other")) }},
		{"wrong engine files digest", func(_ *ModelEntry, e *engineRelease) { e.files = testSHA([]byte("other")) }},
		{"no engine files digest", func(_ *ModelEntry, e *engineRelease) { e.files = "" }},
		{"no engine hash", func(_ *ModelEntry, e *engineRelease) { e.sha256 = "" }},
		{"no projector hash", func(m *ModelEntry, _ *engineRelease) { m.Projector.SHA256 = "" }},
		{"placeholder model hash", func(m *ModelEntry, _ *engineRelease) { m.SHA256 = UnreleasedMLXSentinel }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry, engine, _ := testInstall(t)
			tt.change(&entry, &engine)
			home := t.TempDir()
			if err := install(t.Context(), home, entry, engine, func(InstallProgress) {}); err == nil {
				t.Fatal("expected an error")
			}
			if LlamaServerRuntimeReady(home) && checkModelFiles(home, entry) == nil {
				t.Error("a rejected install must not look usable")
			}
		})
	}
}

func TestInstallCancelled(t *testing.T) {
	entry, engine, _ := testInstall(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := install(ctx, t.TempDir(), entry, engine, func(InstallProgress) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("install = %v, want context.Canceled", err)
	}
}

func TestMissingBytes(t *testing.T) {
	home := t.TempDir()
	entry := ModelEntry{SizeBytes: 100, Filename: "m.gguf", Projector: ModelFile{SizeBytes: 50, Filename: "p.gguf"}}
	check := func(when string, want int64) {
		t.Helper()
		if got := missingBytes(home, entry); got != want {
			t.Errorf("%s: missingBytes = %d, want %d", when, got, want)
		}
	}
	check("nothing downloaded", 150)
	writeTestFile(t, ModelDownloadPath(home, "m.gguf.partial"), strings.Repeat("x", 30))
	check("partial model", 120)
	writeTestFile(t, ModelDownloadPath(home, "m.gguf"), strings.Repeat("x", 100))
	writeTestFile(t, ModelDownloadPath(home, "p.gguf"), strings.Repeat("x", 60))
	check("complete, one file from a larger older version", 0)
}

// writeInstalledModel creates files with the exact sizes the registry expects.
// They are sparse, so they take no real disk space.
func writeInstalledModel(t *testing.T, home, name string) ModelEntry {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("multi-gigabyte sparse files are not practical on Windows, which has no engine build")
	}
	entry, ok := LookupModel(name, "llamacpp")
	if !ok {
		t.Fatalf("model %q not in registry", name)
	}
	writeTestFile(t, LlamaServerBinaryPath(home), "server")
	for _, file := range entry.Files() {
		path := ModelDownloadPath(home, file.Filename)
		writeTestFile(t, path, "")
		if err := os.Truncate(path, file.SizeBytes); err != nil {
			t.Fatal(err)
		}
	}
	return entry
}

func TestOpenModel(t *testing.T) {
	const name = "gemma-4-e2b-it"
	tests := []struct {
		label         string
		name, backend string
		damage        func(t *testing.T, home string, entry ModelEntry)
		ok            bool
	}{
		{label: "installed", name: name, backend: "llamacpp", ok: true},
		{label: "unknown model", name: "../../etc/passwd", backend: "llamacpp"},
		{label: "unknown backend", name: name, backend: "other"},
		{label: "unavailable backend", name: name, backend: "mlx"},
		{label: "model missing", name: name, backend: "llamacpp", damage: func(t *testing.T, home string, entry ModelEntry) {
			if err := os.Remove(ModelDownloadPath(home, entry.Filename)); err != nil {
				t.Fatal(err)
			}
		}},
		{label: "model from an older version", name: name, backend: "llamacpp", damage: func(t *testing.T, home string, entry ModelEntry) {
			if err := os.Truncate(ModelDownloadPath(home, entry.Filename), entry.SizeBytes-1); err != nil {
				t.Fatal(err)
			}
		}},
		{label: "projector missing", name: name, backend: "llamacpp", damage: func(t *testing.T, home string, entry ModelEntry) {
			if err := os.Remove(ModelDownloadPath(home, entry.Projector.Filename)); err != nil {
				t.Fatal(err)
			}
		}},
		{label: "only an older engine", name: name, backend: "llamacpp", damage: func(t *testing.T, home string, _ ModelEntry) {
			if err := os.RemoveAll(LlamaServerDir(home)); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(home, "bin", "llama-server"), "old engine")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			home := t.TempDir()
			entry := writeInstalledModel(t, home, name)
			if tt.damage != nil {
				tt.damage(t, home, entry)
			}
			provider, _, err := OpenModel(home, tt.name, tt.backend, nil)
			if tt.ok {
				if err != nil {
					t.Fatalf("OpenModel: %v", err)
				}
				if got := provider.ModelInfo().Name; got != name {
					t.Errorf("provider model = %q, want %q", got, name)
				}
				return
			}
			if !errors.Is(err, ErrSetupIncomplete) {
				t.Errorf("OpenModel error = %v, want ErrSetupIncomplete", err)
			}
		})
	}
}

func TestRemoveModelsKeepsOtherModels(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"a.gguf", "b.gguf.partial", "face.onnx", "face.onnx.partial", verifiedModelsFile} {
		writeTestFile(t, ModelDownloadPath(home, name), "x")
	}
	if err := RemoveModels(home); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, filepath.Join(home, "models")); got != "face.onnx face.onnx.partial" {
		t.Errorf("models folder = %q, want only the face models", got)
	}
	if err := RemoveModels(t.TempDir()); err != nil {
		t.Errorf("missing folder should not be an error: %v", err)
	}
}
