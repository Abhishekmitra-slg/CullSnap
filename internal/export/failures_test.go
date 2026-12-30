package export

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/video"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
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

func TestExportSelections_BadFileDoesNotStopTheRest(t *testing.T) {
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

	result, err := ExportSelections([]model.Photo{
		{Path: first}, {Path: missing}, {Path: unreadable}, {Path: last},
	}, dest)
	if err != nil {
		t.Fatalf("ExportSelections failed: %v", err)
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

func TestExportSelections_UnusableDestination(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	writeFile(t, blocker, "not a directory")

	if _, err := ExportSelections(nil, filepath.Join(blocker, "session")); err == nil {
		t.Error("expected an error when the destination cannot be created")
	}
}

func TestUniquePath_StatErrorDoesNotLoop(t *testing.T) {
	// Longer than any filesystem allows, so Stat fails with something other than "not exist".
	path := filepath.Join(t.TempDir(), strings.Repeat("x", 5000)+".jpg")
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports over-long names as not existing")
	}
	if _, err := uniquePath(path); err == nil {
		t.Error("expected an error")
	}
}

// installRealFFmpeg makes video.Init pick up the ffmpeg on PATH instead of downloading it.
func installRealFFmpeg(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("relies on HOME and symlinks")
	}
	home := t.TempDir()
	binDir := filepath.Join(home, ".cullsnap", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		path, err := exec.LookPath(name)
		if err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is required in CI: %v", name, err)
			}
			t.Skipf("%s not on PATH: %v", name, err)
		}
		if err := os.Symlink(path, filepath.Join(binDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	if err := video.Init(); err != nil {
		t.Fatalf("video.Init failed: %v", err)
	}
	return video.FFmpegPath()
}

func TestExportSelections_RealVideo(t *testing.T) {
	ffmpeg := installRealFFmpeg(t)
	src, dest := t.TempDir(), t.TempDir()
	good := filepath.Join(src, "good.mp4")
	out, err := exec.Command(ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=25:duration=20",
		"-c:v", "mpeg4", "-g", "25", good).CombinedOutput()
	if err != nil {
		t.Fatalf("failed to generate test video: %v: %s", err, out)
	}
	corrupt := filepath.Join(src, "corrupt.mp4")
	writeFile(t, corrupt, "this is not a video")

	result, err := ExportSelections([]model.Photo{
		{Path: corrupt, IsVideo: true, TrimStart: 10, TrimEnd: 15},
		{Path: good, IsVideo: true, TrimStart: 10, TrimEnd: 15},
	}, dest)
	if err != nil {
		t.Fatalf("ExportSelections failed: %v", err)
	}
	if len(result.Failures) != 1 || result.Failures[0].Path != corrupt {
		t.Errorf("Failures = %+v, want only %s", result.Failures, corrupt)
	}
	if got, want := destNames(t, dest), []string{"good.mp4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("destination holds %v, want %v", got, want)
	}

	length, err := video.GetDuration(filepath.Join(dest, "good.mp4"))
	if err != nil {
		t.Fatalf("GetDuration failed: %v", err)
	}
	if math.Abs(length-5) > 0.25 {
		t.Errorf("exported clip is %.3fs, want about 5s", length)
	}
}
