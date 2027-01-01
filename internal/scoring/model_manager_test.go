package scoring

import (
	"context"
	"crypto/sha256"
	"cullsnap/internal/provision"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestModelManager_ModelsDir(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatalf("NewModelManager: %v", err)
	}

	info, err := os.Stat(mm.modelsDir)
	if err != nil {
		t.Fatalf("models dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("models dir is not a directory")
	}
	// Windows does not report Unix permission bits.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("models dir perm = %o, want 700", info.Mode().Perm())
	}
}

func TestModelManager_IsDownloaded(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	mm.Register(ModelSpec{
		Name:     "test-model",
		URL:      "https://example.com/model.onnx",
		SHA256:   "abc123",
		Filename: "model.onnx",
	})

	if mm.IsDownloaded("test-model") {
		t.Error("should not be downloaded before file exists")
	}

	// Create the model file.
	modelPath := filepath.Join(mm.modelsDir, "model.onnx")
	if err := os.WriteFile(modelPath, []byte("fake model data"), 0o600); err != nil {
		t.Fatal(err)
	}

	if !mm.IsDownloaded("test-model") {
		t.Error("should be downloaded after file exists")
	}
}

func TestModelManager_IsDownloaded_UnknownModel(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	if mm.IsDownloaded("nonexistent") {
		t.Error("unknown model should not be downloaded")
	}
}

func TestModelManager_ModelPath(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	mm.Register(ModelSpec{
		Name:     "blazeface",
		URL:      "https://example.com/blaze.onnx",
		SHA256:   "abc",
		Filename: "blaze.onnx",
	})

	got := mm.ModelPath("blazeface")
	want := filepath.Join(mm.modelsDir, "blaze.onnx")
	if got != want {
		t.Errorf("ModelPath = %q, want %q", got, want)
	}

	if mm.ModelPath("nonexistent") != "" {
		t.Error("unknown model should return empty path")
	}
}

// TestModelManager_VerifiedPath verifies that only a file with the pinned content
// can be loaded, also one that was on disk before this version.
func TestModelManager_VerifiedPath(t *testing.T) {
	const content = "test model content"
	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, hash := range map[string]string{
		"intact":   fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
		"changed":  fmt.Sprintf("%x", sha256.Sum256([]byte("other"))),
		"unpinned": "",
	} {
		mm.Register(ModelSpec{Name: name, Filename: name + ".onnx", SHA256: hash})
		if err := os.WriteFile(mm.ModelPath(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mm.Register(ModelSpec{Name: "missing", Filename: "missing.onnx", SHA256: strings.Repeat("a", 64)})

	if path, err := mm.VerifiedPath("intact"); err != nil || path != mm.ModelPath("intact") {
		t.Errorf("intact model = %q, %v", path, err)
	}
	if _, err := mm.VerifiedPath("changed"); !errors.Is(err, provision.ErrChecksumMismatch) {
		t.Errorf("changed model: %v, want a checksum mismatch", err)
	}
	for _, name := range []string{"unpinned", "missing", "unknown"} {
		if path, err := mm.VerifiedPath(name); err == nil || path != "" {
			t.Errorf("%s model = %q, want an error", name, path)
		}
	}
}

func TestModelManager_Download_BadURL(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	mm.Register(ModelSpec{
		Name:     "bad-model",
		URL:      "http://localhost:1/nonexistent.onnx",
		SHA256:   "abc",
		Filename: "bad.onnx",
	})

	err = mm.Download(context.Background(), "bad-model")
	if err == nil {
		t.Error("download from bad URL should fail")
	}
}

func TestModelManager_Download_UnknownModel(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	err = mm.Download(context.Background(), "nonexistent")
	if err == nil {
		t.Error("download of unknown model should fail")
	}
}

func TestModelManager_RegisterAll(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	specs := []ModelSpec{
		{Name: "model-a", Filename: "a.onnx", URL: "https://example.com/a.onnx", SHA256: "aaa"},
		{Name: "model-b", Filename: "b.onnx", URL: "https://example.com/b.onnx", SHA256: "bbb"},
	}
	mm.RegisterAll(specs)

	if mm.ModelPath("model-a") == "" {
		t.Error("model-a should be registered")
	}
	if mm.ModelPath("model-b") == "" {
		t.Error("model-b should be registered")
	}
}

func TestModelManager_AllDownloaded_Empty(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	if mm.AllDownloaded() {
		t.Error("AllDownloaded should be false when no models are registered")
	}
}

func TestModelManager_AllDownloaded_SomePresent(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	specs := []ModelSpec{
		{Name: "present", Filename: "present.onnx", URL: "https://example.com/present.onnx", SHA256: "p"},
		{Name: "missing", Filename: "missing.onnx", URL: "https://example.com/missing.onnx", SHA256: "m"},
	}
	mm.RegisterAll(specs)

	// Create only the first model file.
	presentPath := filepath.Join(mm.modelsDir, "present.onnx")
	if err := os.WriteFile(presentPath, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	if mm.AllDownloaded() {
		t.Error("AllDownloaded should be false when some models are missing")
	}
}

func TestModelManager_RegisteredModels(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatal(err)
	}

	specs := []ModelSpec{
		{Name: "x", Filename: "x.onnx", URL: "https://example.com/x.onnx", SHA256: "x"},
		{Name: "y", Filename: "y.onnx", URL: "https://example.com/y.onnx", SHA256: "y"},
	}
	mm.RegisterAll(specs)

	registered := mm.RegisteredModels()
	if len(registered) != 2 {
		t.Errorf("RegisteredModels count = %d, want 2", len(registered))
	}
}

func TestModelManager_Download_RequiresHash(t *testing.T) {
	requested := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requested = true }))
	defer srv.Close()

	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mm.Register(ModelSpec{Name: "unpinned", Filename: "unpinned.onnx", URL: srv.URL})

	if err := mm.Download(context.Background(), "unpinned"); err == nil {
		t.Error("expected a model without a hash to be refused")
	}
	if requested || mm.IsDownloaded("unpinned") {
		t.Error("model without a hash was downloaded")
	}
}

// TestModelManager_DownloadAll_ReplacesDamagedFile verifies that downloading again
// repairs a model that is on disk but damaged, and leaves an intact one alone.
func TestModelManager_DownloadAll_ReplacesDamagedFile(t *testing.T) {
	const content = "model"
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		fmt.Fprint(w, content)
	}))
	defer srv.Close()
	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mm.Register(ModelSpec{
		Name: "model", URL: srv.URL, Filename: "model.onnx", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
	})
	path := mm.ModelPath("model")
	if err := os.WriteFile(path, []byte("mod"), 0o600); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := mm.DownloadAll(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != content {
		t.Errorf("model = %q, error %v", got, err)
	}
	if requests != 1 {
		t.Errorf("%d downloads, want 1", requests)
	}
}

// The progress of a download counts only what has to be fetched, and ends at its total.
func TestModelManager_DownloadAll_Progress(t *testing.T) {
	content := strings.Repeat("m", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, content)
	}))
	defer srv.Close()
	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"present", "first", "second"} {
		mm.Register(ModelSpec{
			Name: name, URL: srv.URL, Filename: name + ".onnx", Size: int64(len(content)),
			SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
		})
	}
	if err := os.WriteFile(mm.ModelPath("present"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	var seen []int64
	err = mm.DownloadAll(t.Context(), func(name string, downloaded, total int64) {
		if name == "present" || total != 2*int64(len(content)) {
			t.Fatalf("progress for %s of %d", name, total)
		}
		seen = append(seen, downloaded)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) < 5 || !slices.IsSorted(seen) || seen[0] != 0 || seen[len(seen)-1] != 2*int64(len(content)) {
		t.Errorf("progress = %v, want several steps from 0 to %d", seen, 2*len(content))
	}
}

// An optional model whose source is gone must not keep a required one from arriving,
// even though its name sorts first.
func TestModelManager_DownloadAll_OptionalModelGone(t *testing.T) {
	const content = "model"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, content)
	}))
	defer srv.Close()
	mm, err := NewModelManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	mm.Register(ModelSpec{Name: "a-extra", URL: srv.URL + "/gone", Filename: "a.onnx", SHA256: sum, Optional: true})
	mm.Register(ModelSpec{Name: "z-needed", URL: srv.URL + "/ok", Filename: "z.onnx", SHA256: sum})

	if err := mm.DownloadAll(t.Context(), nil); err != nil {
		t.Fatalf("DownloadAll() = %v, want nil", err)
	}
	if !mm.IsDownloaded("z-needed") || mm.IsDownloaded("a-extra") {
		t.Errorf("needed = %v, extra = %v, want only the needed one", mm.IsDownloaded("z-needed"), mm.IsDownloaded("a-extra"))
	}
}
