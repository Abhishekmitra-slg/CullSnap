package storage

import (
	"path/filepath"
	"testing"
)

func TestDirectoryQueries_NativeSeparator(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	defer func() { _ = store.Close() }()

	root := t.TempDir()
	inside := filepath.Join(root, "trip", "a.jpg")
	sibling := filepath.Join(root, "trip2", "b.jpg")
	for _, path := range []string{inside, sibling} {
		if err := store.SaveRating(actor(store), path, 4); err != nil {
			t.Fatalf("failed to save rating: %v", err)
		}
	}

	separator := string(filepath.Separator)
	tests := []struct {
		name string
		dir  string
		want int
	}{
		{"directory", filepath.Join(root, "trip"), 1},
		{"trailing separator", filepath.Join(root, "trip") + separator, 1},
		{"parent", root, 2},
		{"unrelated", filepath.Join(root, "other"), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ratings, err := store.GetRatingsInDirectory(tt.dir)
			if err != nil {
				t.Fatalf("failed to get ratings: %v", err)
			}
			if len(ratings) != tt.want {
				t.Errorf("got %d ratings %v, want %d", len(ratings), ratings, tt.want)
			}
		})
	}
}
