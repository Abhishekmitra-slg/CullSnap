package video

import (
	"cullsnap/internal/logger"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	_ = logger.Init(os.DevNull)
	os.Exit(m.Run())
}

// useRealFFmpeg points the package at the ffmpeg and ffprobe on PATH. In CI a missing
// binary fails the test, so the real-video checks cannot be skipped unnoticed.
func useRealFFmpeg(t *testing.T) {
	t.Helper()
	originalFFmpeg, originalFFprobe := ffmpegPath, ffprobePath
	t.Cleanup(func() { ffmpegPath, ffprobePath = originalFFmpeg, originalFFprobe })

	for name, target := range map[string]*string{"ffmpeg": &ffmpegPath, "ffprobe": &ffprobePath} {
		path, err := exec.LookPath(name)
		if err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is required in CI: %v", name, err)
			}
			t.Skipf("%s not on PATH: %v", name, err)
		}
		*target = path
	}
}

func TestTrimVideo_RealVideoLength(t *testing.T) {
	useRealFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mp4")
	// 20 seconds with a keyframe every second, so cuts can land on whole seconds.
	out, err := exec.Command(ffmpegPath, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=25:duration=20",
		"-c:v", "mpeg4", "-g", "25", src).CombinedOutput()
	if err != nil {
		t.Fatalf("failed to generate test video: %v: %s", err, out)
	}

	tests := []struct {
		name       string
		start, end float64
	}{
		{"middle", 10, 15},
		{"from beginning", 0, 5},
		{"to end", 15, 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "clip.mp4")
			if err := TrimVideo(src, dest, tt.start, tt.end); err != nil {
				t.Fatalf("TrimVideo failed: %v", err)
			}
			got, err := GetDuration(dest)
			if err != nil {
				t.Fatalf("GetDuration failed: %v", err)
			}
			if want := tt.end - tt.start; math.Abs(got-want) > 0.25 {
				t.Errorf("clip length = %.3fs, want about %.3fs", got, want)
			}
		})
	}
}

func TestTrimVideo_InvalidRange(t *testing.T) {
	original := ffmpegPath
	ffmpegPath = "unused"
	defer func() { ffmpegPath = original }()

	if err := TrimVideo("in.mp4", "out.mp4", 5, 5); err == nil {
		t.Error("expected an error for an empty range")
	}
}
