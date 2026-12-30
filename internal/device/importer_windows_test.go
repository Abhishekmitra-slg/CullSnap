//go:build windows

package device

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestImportScript runs the real import script against a drive that is laid out
// like a phone (storage/DCIM/folder/photo). It maps a drive letter, so it only
// runs in CI. Copying from an actual phone (MTP) still needs hardware.
func TestImportScript(t *testing.T) {
	if os.Getenv("CI") == "" {
		t.Skip("maps a drive letter; runs in CI only")
	}
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	const drive = "Y:"
	phone := t.TempDir()
	photos := map[string]string{
		filepath.Join("100APPLE", "IMG_0001.JPG"):        "first",
		filepath.Join("100APPLE", "IMG_0002 [edit].JPG"): "second",
		filepath.Join("101APPLE", "IMG_0003.JPG"):        "third",
	}
	for name, content := range photos {
		path := filepath.Join(phone, "Internal Storage", "DCIM", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("subst", drive, phone).CombinedOutput(); err != nil {
		t.Fatalf("subst: %v: %s", err, out)
	}
	defer func() { _ = exec.Command("subst", drive, "/d").Run() }()

	dest := t.TempDir()
	params, err := json.Marshal(map[string]string{"destDir": dest, "deviceName": "(" + drive + ")"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The second run must recognize the photos instead of copying them again.
	for _, wantEvent := range []string{"copied", "skip"} {
		stdout, stderr, err := runPowerShellWithStdin(ctx, importScript, params)
		if err != nil {
			t.Fatalf("import script failed: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}
		if got := bytes.Count(stdout, []byte(`"type":"`+wantEvent+`"`)); got != len(photos) {
			t.Errorf("got %d %q events, want %d:\n%s", got, wantEvent, len(photos), stdout)
		}
	}
	for name, want := range photos {
		got, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
}
