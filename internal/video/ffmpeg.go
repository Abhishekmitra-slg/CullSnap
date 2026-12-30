package video

import (
	"compress/gzip"
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	thumbnailTimeout = 60 * time.Second
	durationTimeout  = 30 * time.Second
	trimTimeout      = 10 * time.Minute
	versionTimeout   = 10 * time.Second
)

// Paths of the verified tools; empty while a tool is unavailable.
var (
	ffmpegPath  string
	ffprobePath string
)

const ffmpegStaticBase = "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/"

// ffmpegTools holds the pinned ffmpeg and ffprobe builds for one platform.
type ffmpegTools struct {
	ffmpeg  provision.Binary
	ffprobe provision.Binary
}

// ffmpegPlatforms maps "goos/goarch" to its pinned builds. The hashes are of the
// unpacked executables. When changing ffmpegStaticBase, update all of them:
//
//	curl -sL <url> | gunzip | shasum -a 256
var ffmpegPlatforms = map[string]ffmpegTools{
	"darwin/arm64": {
		ffmpeg:  gzTool("ffmpeg-darwin-arm64.gz", "a90e3db6a3fd35f6074b013f948b1aa45b31c6375489d39e572bea3f18336584"),
		ffprobe: gzTool("ffprobe-darwin-arm64.gz", "bb2db6f5d8cef919da12fbf592119a987202a8c060a886f3cab091f9cab90b64"),
	},
	"darwin/amd64": {
		ffmpeg:  gzTool("ffmpeg-darwin-x64.gz", "ebdddc936f61e14049a2d4b549a412b8a40deeff6540e58a9f2a2da9e6b18894"),
		ffprobe: gzTool("ffprobe-darwin-x64.gz", "fa3add0ce901f7241abe0dfc0155d958fc834aca3f8ce61f87cc712ae669c1e0"),
	},
	"linux/amd64": {
		ffmpeg:  gzTool("ffmpeg-linux-x64.gz", "e7e7fb30477f717e6f55f9180a70386c62677ef8a4d4d1a5d948f4098aa3eb99"),
		ffprobe: gzTool("ffprobe-linux-x64.gz", "4f231a1960d83e403d08f7971e271707bec278a9ae18e21b8b5b03186668450d"),
	},
	"windows/amd64": {
		ffmpeg:  gzTool("ffmpeg-win32-x64.gz", "04e1307997530f9cf2fe35cba2ca7e8875ca91da02f89d6c7243df819c94ad00"),
		ffprobe: gzTool("ffprobe-win32-x64.gz", "3a7e2dc003dc2cd1472827e4c7c4f056ae1ae0ae7c5bbc580c99b49827351ba4"),
	},
}

// gzTool describes a gzip-compressed executable from the ffmpeg-static release.
func gzTool(asset, sha256 string) provision.Binary {
	return provision.Binary{
		URL:    ffmpegStaticBase + asset,
		SHA256: sha256,
		Unpack: func(archive io.Reader) (io.Reader, error) { return gzip.NewReader(archive) },
	}
}

// Init makes FFmpeg available, downloading it if needed. Until it succeeds the
// package has no binary to run, so a file that fails verification is never used.
func Init() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to find home directory: %w", err)
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	tools, ok := ffmpegPlatforms[platform]
	if !ok {
		return fmt.Errorf("cannot provision FFmpeg: unsupported platform %s", platform)
	}
	return initTools(filepath.Join(home, ".cullsnap", "bin"), tools)
}

// initTools installs or verifies both tools in binDir and enables those that pass.
func initTools(binDir string, tools ffmpegTools) error {
	ffmpegPath, ffprobePath = "", ""

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	ffmpegDest := filepath.Join(binDir, "ffmpeg"+ext)
	ffprobeDest := filepath.Join(binDir, "ffprobe"+ext)

	// Init runs before the window opens and each tool is about 80 MB, so both are
	// handled at the same time.
	ctx := context.Background()
	var ffmpegErr, ffprobeErr error
	var wg sync.WaitGroup
	wg.Go(func() { ffmpegErr = provision.Ensure(ctx, ffmpegDest, tools.ffmpeg) })
	wg.Go(func() { ffprobeErr = provision.Ensure(ctx, ffprobeDest, tools.ffprobe) })
	wg.Wait()

	if ffprobeErr != nil {
		// ffprobe is non-fatal: ffmpeg alone covers most functionality.
		logger.Log.Warn("video: ffprobe unavailable, continuing without it", "error", ffprobeErr)
	} else {
		ffprobePath = ffprobeDest
	}
	if ffmpegErr != nil {
		return fmt.Errorf("ffmpeg unavailable: %w", ffmpegErr)
	}
	ffmpegPath = ffmpegDest
	logger.Log.Debug("video: FFmpeg ready", "ffmpeg", ffmpegPath, "ffprobe", ffprobePath)
	return nil
}

// FFmpegPath returns the resolved path to the ffmpeg binary, or "" if not available.
func FFmpegPath() string {
	return ffmpegPath
}

// GetDuration returns the duration of a video in seconds.
func GetDuration(path string) (float64, error) {
	if ffprobePath == "" {
		return 0, fmt.Errorf("ffprobe not available — cannot get video duration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), durationTimeout)
	defer cancel()

	// ffprobePath is set to a fixed path under ~/.cullsnap/bin/ during Init, once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffprobePath, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe failed: %w", err)
	}

	strOut := strings.TrimSpace(string(out))
	duration, err := strconv.ParseFloat(strOut, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse duration: %w", err)
	}
	return duration, nil
}

// ExtractThumbnail extracts the first frame of a video to a standard JPEG file.
func ExtractThumbnail(videoPath, outPath string) error {
	if ffmpegPath == "" {
		return fmt.Errorf("ffmpeg not available — cannot extract thumbnail")
	}
	ctx, cancel := context.WithTimeout(context.Background(), thumbnailTimeout)
	defer cancel()

	// Move -ss before -i for fast seeking. Use -update 1 to treat output as a single image.
	// Explicitly set -f mjpeg because output path ends in .tmp
	// ffmpegPath is set to a fixed path under ~/.cullsnap/bin/ during Init, once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpegPath, "-y", "-ss", "0.5", "-i", videoPath, "-vframes", "1", "-update", "1", "-q:v", "2", "-f", "mjpeg", outPath) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	if out, err := cmd.CombinedOutput(); err != nil {
		logger.Log.Warn("ffmpeg thumbnail first attempt failed, trying fallback", "error", err, "output", string(out))
		// Fallback to start of file — reuse same timeout context.
		// ffmpegPath is set to a fixed path under ~/.cullsnap/bin/ during Init, once verified; not user input. #nosec G204
		cmdFallback := hiddenexec.CommandContext(ctx, ffmpegPath, "-y", "-i", videoPath, "-vframes", "1", "-update", "1", "-q:v", "2", "-f", "mjpeg", outPath) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		if outF, errF := cmdFallback.CombinedOutput(); errF != nil {
			logger.Log.Warn("ffmpeg thumbnail fallback also failed", "error", errF, "output", string(outF))
			return fmt.Errorf("ffmpeg thumbnail extraction failed for %s: %w", videoPath, errF)
		}
	}
	return nil
}

// TrimVideo losslessly copies the [start, end) range of src, in seconds from the
// beginning of the file, into dest.
func TrimVideo(src, dest string, start, end float64) error {
	if ffmpegPath == "" {
		return fmt.Errorf("ffmpeg not available — cannot trim video")
	}
	if end <= start {
		return fmt.Errorf("invalid trim range: end %.3fs is not after start %.3fs", end, start)
	}
	startStr := fmt.Sprintf("%.3f", start)
	lengthStr := fmt.Sprintf("%.3f", end-start)

	ctx, cancel := context.WithTimeout(context.Background(), trimTimeout)
	defer cancel()

	logger.Log.Debug("video: trimming", "src", src, "start", startStr, "length", lengthStr)

	// Place -ss before -i for fast seeking (same as ExtractThumbnail).
	// Input-side seek resets output timestamps to zero, so the range must be given
	// as a length (-t). An end position (-to) would be measured from the new zero
	// and produce a clip that is too long by the start offset.
	// ffmpegPath is set to a fixed path under ~/.cullsnap/bin/ during Init, once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-nostdin", "-v", "error", "-y", "-ss", startStr, "-i", src, "-t", lengthStr, "-c", "copy", dest) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg trim failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GetFFmpegVersion returns the FFmpeg version string, or "not installed" if unavailable.
func GetFFmpegVersion() string {
	if ffmpegPath == "" {
		return "not installed"
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()

	// ffmpegPath is set to a fixed path under ~/.cullsnap/bin/ during Init, once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpegPath, "-version") // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	out, err := cmd.Output()
	if err != nil {
		return "not installed"
	}
	// First line: "ffmpeg version N.N.N ..."
	firstLine := strings.SplitN(string(out), "\n", 2)[0]
	parts := strings.Fields(firstLine)
	if len(parts) >= 3 {
		return parts[2]
	}
	return firstLine
}
