package dedupe

import (
	"context"
	"image/color"
	"path/filepath"
	"testing"
)

// The scan has to notice files of unknown types, or it would take their edits away.
func TestFindDuplicates_LeavesEditFileOfUnknownType(t *testing.T) {
	dir := t.TempDir()
	if err := createTestImage(filepath.Join(dir, "a.jpg"), 64, 64, color.RGBA{90, 90, 90, 255}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "a.tif"), "unknown to the app")
	writeFile(t, filepath.Join(dir, "a.xmp"), "edits of the TIFF")
	groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Photos) != 1 || len(groups[0].Photos[0].Sidecars) != 0 {
		t.Errorf("unexpected groups: %+v", groups)
	}
}
