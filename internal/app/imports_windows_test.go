package app

import (
	"cullsnap/internal/paths"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func makeJunction(t *testing.T, junction, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, target).CombinedOutput(); err != nil {
		t.Fatalf("cannot create the junction: %v\n%s", err, out)
	}
}

func TestGetImportsStatus_JunctionToEarlierImports(t *testing.T) {
	a, root := newImportsApp(t)
	photos := makeDir(t, root, "elsewhere", "phone")
	if err := os.WriteFile(filepath.Join(photos, "a.jpg"), []byte("photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(makeDir(t, a.config().CacheDir), "imports")
	makeJunction(t, junction, filepath.Dir(photos))

	status, err := a.GetImportsStatus()
	if err != nil || !slices.Equal(status.EarlierDirs, []string{junction}) {
		t.Errorf("status = %+v, %v; want EarlierDirs [%s]", status, err, junction)
	}
}

func TestUseImportsFolder_JunctionToRefusedFolder(t *testing.T) {
	a, root := newImportsApp(t)
	parent := makeDir(t, root, "photos")
	inCache := makeDir(t, a.Paths.Cache, "imports")
	junction := filepath.Join(parent, paths.ImportsDirName)
	makeJunction(t, junction, inCache)
	for _, dir := range []string{parent, junction} {
		if _, err := a.useImportsFolder(dir); err == nil {
			t.Errorf("useImportsFolder(%q) accepted a junction into the cache", dir)
		}
	}
	if a.config().ImportsDir != "" {
		t.Errorf("ImportsDir = %q, want it unchanged", a.config().ImportsDir)
	}
}
