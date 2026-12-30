package video_test

import (
	"cullsnap/internal/export"
	"cullsnap/internal/model"
	"cullsnap/internal/video"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestExportSelections_RealVideo(t *testing.T) {
	video.UseRealFFmpeg(t)
	src, dest := t.TempDir(), t.TempDir()
	good := filepath.Join(src, "good.mp4")
	out, err := exec.Command(video.FFmpegPath(), "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=25:duration=20",
		"-c:v", "mpeg4", "-g", "25", good).CombinedOutput()
	if err != nil {
		t.Fatalf("failed to generate test video: %v: %s", err, out)
	}
	taken := time.Date(2019, 6, 15, 10, 30, 20, 0, time.UTC)
	if err := os.Chtimes(good, taken, taken); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(src, "corrupt.mp4")
	if err := os.WriteFile(corrupt, []byte("this is not a video"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := export.ExportSelections(t.Context(), []model.Photo{
		{Path: corrupt, IsVideo: true, TrimStart: 10, TrimEnd: 15},
		{Path: good, IsVideo: true, TrimStart: 10, TrimEnd: 15},
	}, dest)
	if err != nil {
		t.Fatalf("ExportSelections failed: %v", err)
	}
	if len(result.Failures) != 1 || result.Failures[0].Path != corrupt {
		t.Errorf("Failures = %+v, want only %s", result.Failures, corrupt)
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "good.mp4" {
		t.Fatalf("destination holds %v, want only good.mp4", entries)
	}

	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(taken) {
		t.Errorf("trimmed clip ModTime = %v, want %v", info.ModTime(), taken)
	}

	length, err := video.GetDuration(filepath.Join(dest, "good.mp4"))
	if err != nil {
		t.Fatalf("GetDuration failed: %v", err)
	}
	if math.Abs(length-5) > 0.25 {
		t.Errorf("exported clip is %.3fs, want about 5s", length)
	}
}
