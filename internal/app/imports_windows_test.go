package app

import (
	"cullsnap/internal/paths"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestUseImportsFolder_JunctionToRefusedFolder(t *testing.T) {
	a, root := newImportsApp(t)
	parent := makeDir(t, root, "photos")
	inCache := makeDir(t, a.Paths.Cache, "imports")
	junction := filepath.Join(parent, paths.ImportsDirName)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, inCache).CombinedOutput(); err != nil {
		t.Fatalf("cannot create the junction: %v\n%s", err, out)
	}
	for _, dir := range []string{parent, junction} {
		if _, err := a.useImportsFolder(dir); err == nil {
			t.Errorf("useImportsFolder(%q) accepted a junction into the cache", dir)
		}
	}
	if a.config().ImportsDir != "" {
		t.Errorf("ImportsDir = %q, want it unchanged", a.config().ImportsDir)
	}
}
