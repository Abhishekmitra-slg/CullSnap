package export

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	_ = logger.Init(os.DevNull)
	os.Exit(m.Run())
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", path, err)
	}
}

// destNames lists everything in dir, hidden entries included, so leftovers are caught.
func destNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestShots_BadFileDoesNotStopTheRest(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	first := filepath.Join(src, "a.jpg")
	missing := filepath.Join(src, "missing.jpg")
	// A directory opens but fails on read, so the copy breaks after the output exists.
	unreadable := filepath.Join(src, "unreadable.jpg")
	last := filepath.Join(src, "z.jpg")
	writeFile(t, first, "first")
	writeFile(t, last, "last")
	if err := os.Mkdir(unreadable, 0o755); err != nil {
		t.Fatal(err)
	}

	result, err := Shots(t.Context(), []model.Photo{
		{Path: first}, {Path: missing}, {Path: unreadable}, {Path: last},
	}, dest, DefaultOptions(), nil)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}

	if want := []string{first, last}; !reflect.DeepEqual(result.Exported, want) {
		t.Errorf("Exported = %v, want %v", result.Exported, want)
	}
	if len(result.Failures) != 2 || result.Failures[0].Path != missing || result.Failures[1].Path != unreadable {
		t.Fatalf("Failures = %+v, want missing and unreadable", result.Failures)
	}
	for _, f := range result.Failures {
		if f.Reason == "" {
			t.Errorf("no reason given for %s", f.Path)
		}
	}
	if got, want := destNames(t, dest), []string{"a.jpg", "z.jpg"}; !reflect.DeepEqual(got, want) {
		t.Errorf("destination holds %v, want %v", got, want)
	}
}

func TestShots_KeepsModTime(t *testing.T) {
	// Whole, even seconds survive the coarsest filesystems (FAT stores 2s steps).
	taken := time.Date(2019, 6, 15, 10, 30, 20, 0, time.UTC)

	tests := []struct {
		name  string
		photo model.Photo
	}{
		{name: "photo", photo: model.Photo{}},
		// A trim range that cannot be applied is exported as a plain copy.
		{name: "video with unusable trim range", photo: model.Photo{IsVideo: true, TrimStart: 5}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, dest := t.TempDir(), t.TempDir()
			tt.photo.Path = filepath.Join(src, "a.jpg")
			writeFile(t, tt.photo.Path, "data")
			if err := os.Chtimes(tt.photo.Path, taken, taken); err != nil {
				t.Fatal(err)
			}
			// An existing file of the same name makes the export pick another one.
			writeFile(t, filepath.Join(dest, "a.jpg"), "already there")

			result, err := Shots(context.Background(), []model.Photo{tt.photo}, dest, DefaultOptions(), nil)
			if err != nil || len(result.Failures) != 0 {
				t.Fatalf("export failed: %v %+v", err, result.Failures)
			}

			info, err := os.Stat(filepath.Join(dest, "a_1.jpg"))
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(taken) {
				t.Errorf("ModTime = %v, want %v", info.ModTime(), taken)
			}
		})
	}
}

func TestKeepModTime_Errors(t *testing.T) {
	dir := t.TempDir()
	present, missing := filepath.Join(dir, "present"), filepath.Join(dir, "missing")
	writeFile(t, present, "data")

	if err := keepModTime(missing, present); err == nil {
		t.Error("expected an error for a missing source")
	}
	if err := keepModTime(present, missing); err == nil {
		t.Error("expected an error for a missing destination")
	}
}

func TestShots_UnusableDestination(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	writeFile(t, blocker, "not a directory")

	if _, err := Shots(t.Context(), nil, filepath.Join(blocker, "session"), DefaultOptions(), nil); err == nil {
		t.Error("expected an error when the destination cannot be created")
	}
}
