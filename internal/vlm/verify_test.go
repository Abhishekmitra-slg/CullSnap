package vlm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestPinnedEngineFiles compares the pinned digests with the release archives, if
// they are in testdata/engine. When the build changes, download them there and run
// it: for a wrong pin it prints the right one.
func TestPinnedEngineFiles(t *testing.T) {
	for _, platform := range LlamaServerPlatforms() {
		if len(llamaServerFilesDigests[platform]) != 64 {
			t.Errorf("no digest for the engine files on %s", platform)
		}
	}
	const archives = "testdata/engine"
	if _, err := os.Stat(archives); err != nil {
		t.Skip("the release archives are not in " + archives)
	}
	for platform, url := range llamaServerURLs {
		archive := filepath.Join(archives, filepath.Base(url))
		if got, err := hashFile(t.Context(), archive); err != nil || got != llamaServerSHA256s[platform] {
			t.Errorf("archive for %s: %s, %v", platform, got, err)
			continue
		}
		dir := filepath.Join(t.TempDir(), "engine")
		if _, err := ExtractLlamaServer(archive, dir); err != nil {
			t.Fatal(err)
		}
		if err := verifyEngine(t.Context(), dir, llamaServerFilesDigests[platform]); err != nil {
			t.Errorf("%s: %v", platform, err)
		}
	}
}

func TestVerifyEngine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there, and no Windows build is installed anyway")
	}
	tests := []struct {
		name   string
		change func(dir string) error
		ok     bool
	}{
		{"untouched", func(string) error { return nil }, true},
		{"opened in Finder", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), 0o600)
		}, true},
		{"library changed", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "libggml.so.1.2"), []byte("LIBRARY"), 0o600)
		}, false},
		{"library added", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "libggml-extra.so"), []byte("x"), 0o600)
		}, false},
		{"library missing", func(dir string) error { return os.Remove(filepath.Join(dir, "libggml.so.1.2")) }, false},
		{"link redirected", func(dir string) error {
			link := filepath.Join(dir, "libggml.so.1")
			return errors.Join(os.Remove(link), os.Symlink("llama-server", link))
		}, false},
		{"folder added", func(dir string) error { return os.Mkdir(filepath.Join(dir, "plugins"), 0o755) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "llama-server"), "server")
			writeTestFile(t, filepath.Join(dir, "libggml.so.1.2"), "library")
			if err := os.Symlink("libggml.so.1.2", filepath.Join(dir, "libggml.so.1")); err != nil {
				t.Fatal(err)
			}
			want, err := engineDigest(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := tt.change(dir); err != nil {
				t.Fatal(err)
			}
			if err := verifyEngine(t.Context(), dir, want); (err == nil) != tt.ok {
				t.Errorf("verifyEngine = %v, want ok %v", err, tt.ok)
			}
		})
	}
	if err := verifyEngine(t.Context(), t.TempDir(), ""); err == nil {
		t.Error("an engine without a pinned digest was accepted")
	}
}

func TestVerifyModels(t *testing.T) {
	home := t.TempDir()
	file := ModelFile{Filename: "m.gguf", SHA256: testSHA([]byte("weights"))}
	path := ModelDownloadPath(home, file.Filename)
	date := time.Now().Add(-time.Hour)
	write := func(content string, date time.Time) {
		t.Helper()
		writeTestFile(t, path, content)
		if err := os.Chtimes(path, date, date); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, ok bool) {
		t.Helper()
		if err := verifyModels(t.Context(), home, []ModelFile{file}, nil); (err == nil) != ok {
			t.Errorf("%s: %v, want ok %v", when, err, ok)
		}
	}

	check("missing file", false)
	write("WEIGHTS", date)
	check("wrong content that was never checked", false)
	check("wrong content again", false)
	write("weights", date)
	check("right content", true)

	// Same size and date: the known limit, which also shows that the file is not read.
	write("WEIGHTS", date)
	check("changed without a trace", true)
	write("WEIGHTS", date.Add(time.Nanosecond*1000))
	check("changed", false)
	write("weights!", date)
	check("longer", false)

	write("weights", date)
	writeTestFile(t, verifiedModelsPath(home), "damaged")
	check("damaged record", true)

	// A new version of the app can expect another file under the same name.
	file.SHA256 = testSHA([]byte("newer"))
	check("other pin", false)
	file.SHA256 = ""
	check("no pin", false)
}

func TestVerifyModelsCancelled(t *testing.T) {
	home := t.TempDir()
	writeTestFile(t, ModelDownloadPath(home, "m.gguf"), "weights")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := verifyModels(ctx, home, []ModelFile{{Filename: "m.gguf", SHA256: testSHA([]byte("weights"))}}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("verifyModels = %v, want context.Canceled", err)
	}
}

// TestStartRefusesChangedFiles verifies that the engine does not run if its files
// are not the pinned ones, and that the app can tell why.
func TestStartRefusesChangedFiles(t *testing.T) {
	home := t.TempDir()
	const name = "gemma-4-e2b-it"
	writeInstalledModel(t, home, name) // a fake program and empty models of the right size
	provider, _, err := OpenModel(home, name, "llamacpp", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(DefaultManagerConfig(), nil)
	m.SetProvider(provider)
	err = m.EnsureRunning(t.Context())
	if !errors.Is(err, ErrSetupIncomplete) || !errors.Is(err, ErrEngineUnavailable) {
		t.Errorf("EnsureRunning = %v, want ErrSetupIncomplete and ErrEngineUnavailable", err)
	}
}

// TestVerifyModelsProgress verifies that the check reports only what it reads, and
// always its end, so that the window can show it and stop showing it.
func TestVerifyModelsProgress(t *testing.T) {
	home := t.TempDir()
	content := strings.Repeat("x", 3<<20)
	files := []ModelFile{
		{Filename: "a.gguf", SHA256: testSHA([]byte(content))},
		{Filename: "b.gguf", SHA256: testSHA([]byte(content))},
	}
	for _, file := range files {
		writeTestFile(t, ModelDownloadPath(home, file.Filename), content)
	}
	check := func(want string) {
		t.Helper()
		var got []int
		_ = verifyModels(t.Context(), home, files, func(percent int) { got = append(got, percent) })
		if fmt.Sprint(got) != want {
			t.Errorf("progress = %v, want %s", got, want)
		}
	}

	check("[0 16 33 50 66 83 99 100]")
	check("[]")

	writeTestFile(t, ModelDownloadPath(home, "b.gguf"), content[1:])
	check("[0 33 66 99 100]")
}
