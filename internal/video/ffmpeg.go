package video

import (
	"compress/gzip"
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"errors"
	"fmt"
	"io"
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

// Paths of the verified tools; empty while a tool is unavailable. They change while the
// app runs, because the first download goes on behind the open window.
var (
	toolsMu     sync.RWMutex
	ffmpegPath  string
	ffprobePath string
	installing  bool
)

// tool returns the path of a verified tool, or an error for the user.
func tool(name string, path *string) (string, error) {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	switch {
	case *path != "":
		return *path, nil
	case installing:
		return "", fmt.Errorf("%s is still being downloaded, try again in a few minutes", name)
	default:
		return "", fmt.Errorf("%s is not available", name)
	}
}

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

// Init enables the tools that an earlier Install left in cullsnapDir. It never uses the
// network, so it can run before the window opens. The error says what is missing.
func Init(cullsnapDir string) error {
	return initTools(context.Background(), cullsnapDir, func(_ context.Context, path string, b provision.Binary) error {
		return provision.Verify(path, b.SHA256)
	})
}

// Install makes FFmpeg available, downloading about 160 MB if needed. Until a tool
// passes verification the package has no path for it, so a bad file is never used.
func Install(ctx context.Context, cullsnapDir string) error {
	setInstalling(true)
	defer setInstalling(false)
	return initTools(ctx, cullsnapDir, provision.Ensure)
}

func setInstalling(now bool) {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	installing = now
}

// Ready reports whether both tools are available.
func Ready() bool {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	return ffmpegPath != "" && ffprobePath != ""
}

func initTools(ctx context.Context, cullsnapDir string, ensure func(ctx context.Context, path string, b provision.Binary) error) error {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	tools, ok := ffmpegPlatforms[platform]
	if !ok {
		return fmt.Errorf("cannot provision FFmpeg: unsupported platform %s", platform)
	}
	return enableTools(ctx, filepath.Join(cullsnapDir, "bin"), tools, ensure)
}

// enableTools enables each tool in binDir for which ensure succeeds.
func enableTools(ctx context.Context, binDir string, tools ffmpegTools, ensure func(ctx context.Context, path string, b provision.Binary) error) error {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	enable := func(name string, b provision.Binary, path *string) error {
		dest := filepath.Join(binDir, name+ext)
		err := ensure(ctx, dest, b)
		toolsMu.Lock()
		defer toolsMu.Unlock()
		if err != nil {
			*path = ""
			return fmt.Errorf("%s unavailable: %w", name, err)
		}
		*path = dest
		logger.Log.Debug("video: tool ready", "path", dest)
		return nil
	}

	// Each tool is about 80 MB, so both are handled at the same time.
	var ffmpegErr, ffprobeErr error
	var wg sync.WaitGroup
	wg.Go(func() { ffmpegErr = enable("ffmpeg", tools.ffmpeg, &ffmpegPath) })
	wg.Go(func() { ffprobeErr = enable("ffprobe", tools.ffprobe, &ffprobePath) })
	wg.Wait()
	return errors.Join(ffmpegErr, ffprobeErr)
}

// FFmpegPath returns the resolved path to the ffmpeg binary, or "" if not available.
func FFmpegPath() string {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	return ffmpegPath
}

// GetDuration returns the duration of a video in seconds.
func GetDuration(path string) (float64, error) {
	ffprobe, err := tool("ffprobe", &ffprobePath)
	if err != nil {
		return 0, fmt.Errorf("cannot get video duration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), durationTimeout)
	defer cancel()

	// ffprobe is a fixed path under ~/.cullsnap/bin/, set once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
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
	ffmpeg, err := tool("FFmpeg", &ffmpegPath)
	if err != nil {
		return fmt.Errorf("cannot extract thumbnail: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), thumbnailTimeout)
	defer cancel()

	// Move -ss before -i for fast seeking. Use -update 1 to treat output as a single image.
	// Explicitly set -f mjpeg because output path ends in .tmp
	// ffmpeg is a fixed path under ~/.cullsnap/bin/, set once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpeg, "-y", "-ss", "0.5", "-i", videoPath, "-vframes", "1", "-update", "1", "-q:v", "2", "-f", "mjpeg", outPath) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	if out, err := cmd.CombinedOutput(); err != nil {
		logger.Log.Warn("ffmpeg thumbnail first attempt failed, trying fallback", "error", err, "output", string(out))
		// Fallback to start of file — reuse same timeout context.
		// ffmpeg is a fixed path under ~/.cullsnap/bin/, set once verified; not user input. #nosec G204
		cmdFallback := hiddenexec.CommandContext(ctx, ffmpeg, "-y", "-i", videoPath, "-vframes", "1", "-update", "1", "-q:v", "2", "-f", "mjpeg", outPath) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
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
	ffmpeg, err := tool("FFmpeg", &ffmpegPath)
	if err != nil {
		return fmt.Errorf("cannot trim video: %w", err)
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
	// ffmpeg is a fixed path under ~/.cullsnap/bin/, set once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpeg, "-hide_banner", "-nostdin", "-v", "error", "-y", "-ss", startStr, "-i", src, "-t", lengthStr, "-c", "copy", dest) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg trim failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GetFFmpegVersion returns the FFmpeg version string, or "not installed" if unavailable.
func GetFFmpegVersion() string {
	ffmpeg := FFmpegPath()
	if ffmpeg == "" {
		return "not installed"
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()

	// ffmpeg is a fixed path under ~/.cullsnap/bin/, set once verified; not user input. #nosec G204
	cmd := hiddenexec.CommandContext(ctx, ffmpeg, "-version") // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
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
