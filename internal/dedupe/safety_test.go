package dedupe

import (
	"context"
	"cullsnap/internal/filemove"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/corona10/goimagehash"
)

// writeFile creates a throwaway file with known content.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindDuplicates_RerunMovesNothing(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg", filepath.Join("sub", "d.jpg")} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := createTestImage(path, 100, 100, color.RGBA{255, 0, 0, 255}); err != nil {
			t.Fatal(err)
		}
	}

	run := func() {
		t.Helper()
		groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		groups, err = SelectKeepers(context.Background(), groups, 8, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var photos [][]string
		for _, g := range groups {
			for _, p := range g.Photos {
				if !p.IsUnique {
					photos = append(photos, p.Files())
				}
			}
		}
		if _, errs := filemove.All(context.Background(), photos, DuplicatesDirName, nil, nil); len(errs) > 0 {
			t.Fatal(errs)
		}
	}

	run()
	first := listFiles(t, dir)
	run()
	second := listFiles(t, dir)
	if len(first) != 4 || len(second) != 4 {
		t.Fatalf("lost files: first=%v second=%v", first, second)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Errorf("re-run moved files:\nfirst  %v\nsecond %v", first, second)
			break
		}
	}
}

// listFiles returns every regular file below dir, in lexical order.
func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestFindDuplicates_SkipsDuplicatesFolderInAnyCase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Duplicates", "a.jpg")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createTestImage(path, 100, 100, color.RGBA{255, 0, 0, 255}); err != nil {
		t.Fatal(err)
	}
	groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Errorf("expected the folder to be skipped, got %d groups", len(groups))
	}
}

// Photo b is close to both a and c, but a and c are far apart. FindDuplicates
// alone keeps b and c, so a second run would move one of them.
func TestSelectKeepers_NoTwoKeptPhotosAreSimilar(t *testing.T) {
	dir := t.TempDir()
	photo := func(name string, hash uint64, size int) *PhotoInfo {
		path := filepath.Join(dir, name)
		if err := createTestImage(path, size, size, color.RGBA{255, 0, 0, 255}); err != nil {
			t.Fatal(err)
		}
		return &PhotoInfo{Path: path, Hash: goimagehash.NewImageHash(hash, goimagehash.DHash)}
	}
	a, b, c := photo("a.jpg", 0, 100), photo("b.jpg", 0x1F, 100), photo("c.jpg", 0x3FF, 100)
	far := photo("far.jpg", 0xFFFFFFFF00000000, 100)
	groups := []*DuplicateGroup{{Photos: []*PhotoInfo{a, b}}, {Photos: []*PhotoInfo{c}}, {Photos: []*PhotoInfo{far}}}
	// The AI score makes b the kept photo of the first group.
	aiScore := scoresFavoring(b.Path)

	groups, err := SelectKeepers(context.Background(), groups, 8, "", nil, aiScore)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || len(groups[0].Photos) != 3 || len(groups[1].Photos) != 1 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	if a.IsUnique || !b.IsUnique || c.IsUnique || !far.IsUnique {
		t.Errorf("kept a=%v b=%v c=%v far=%v, want only b and far", a.IsUnique, b.IsUnique, c.IsUnique, far.IsUnique)
	}
}
