package export

import (
	"cullsnap/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestShots(t *testing.T) {
	srcDir, err := os.MkdirTemp("", "cullsnap_export_src")
	if err != nil {
		t.Fatalf("Failed to create src dir: %v", err)
	}
	defer os.RemoveAll(srcDir)

	destDir, err := os.MkdirTemp("", "cullsnap_export_dest")
	if err != nil {
		t.Fatalf("Failed to create dest dir: %v", err)
	}
	defer os.RemoveAll(destDir)

	srcFiles := []string{"photo1.jpg", "photo2.jpg"}
	var photos []model.Photo

	for _, f := range srcFiles {
		path := filepath.Join(srcDir, f)
		if err := os.WriteFile(path, []byte("test data"), 0o644); err != nil {
			t.Fatalf("Failed to create source file: %v", err)
		}
		photos = append(photos, model.Photo{Path: path})
	}

	result, err := Shots(t.Context(), photos, destDir, DefaultOptions(), nil)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}

	if len(result.Exported) != 2 {
		t.Errorf("Expected 2 exported files, got %d", len(result.Exported))
	}
	if len(result.Failures) != 0 {
		t.Errorf("Expected no failures, got %v", result.Failures)
	}

	for _, f := range srcFiles {
		destPath := filepath.Join(destDir, f)
		if _, err := os.Stat(destPath); os.IsNotExist(err) {
			t.Errorf("File %s was not copied to destination", f)
		}
	}
}
