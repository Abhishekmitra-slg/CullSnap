package heic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/video"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ConversionVersion has to change whenever photos are converted differently, so that images
// from an older version of the app are not used again. Version 2 joins all tiles.
const ConversionVersion = 2

// CacheKey names the cached thumbnail of a HEIC/HEIF file.
func CacheKey(heicPath string, modTime time.Time) string {
	key := fmt.Sprintf("v%d_%s_%d", ConversionVersion, heicPath, modTime.UnixNano())
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

// ConvertToJPEG converts a HEIC/HEIF file to JPEG.
// If useSips is true (macOS only), it tries sips first with FFmpeg fallback.
func ConvertToJPEG(heicPath, jpegPath string, useSips bool) error {
	if ext := filepath.Ext(heicPath); !raw.IsHEICExt(ext) {
		return fmt.Errorf("heic: unsupported extension %q", ext)
	}
	if _, err := os.Stat(heicPath); err != nil {
		return fmt.Errorf("heic: input file not found: %w", err)
	}
	outDir := filepath.Dir(jpegPath)
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return fmt.Errorf("heic: cannot create output dir: %w", err)
	}
	logger.Log.Debug("heic: converting", "input", heicPath, "output", jpegPath, "useSips", useSips)

	// Callers cache the result, so a converter that stops halfway must not leave a
	// damaged photo under the final name.
	tmp, err := os.CreateTemp(outDir, "heic-*.jpg")
	if err != nil {
		return fmt.Errorf("heic: cannot create temporary file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // gone already if all went well
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("heic: cannot close temporary file: %w", err)
	}
	if err := convertPlatform(heicPath, tmpPath, useSips); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, jpegPath); err != nil {
		return fmt.Errorf("heic: cannot store converted photo: %w", err)
	}
	return nil
}

// IsHEIF reports whether a file named .heic or .heif has content of that kind, since
// some tools save a JPEG under such a name. It is not reliable for other names: MP4
// and CR3 files start the same way.
func IsHEIF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() // read-only
	return hasHEIFHeader(f)
}

// PixelCount returns the resolution of a HEIC/HEIF photo without decoding it.
func PixelCount(heicPath string) (int, error) {
	p, err := readPhoto(heicPath)
	if err != nil {
		return 0, fmt.Errorf("heic: cannot read size of %s: %w", heicPath, err)
	}
	return p.width * p.height, nil
}

// ffmpegPath is replaced in tests.
var ffmpegPath = video.FFmpegPath

// convertFFmpeg is the shared FFmpeg conversion used by all platforms.
func convertFFmpeg(heicPath, jpegPath string) error {
	ffmpegBin := ffmpegPath()
	if ffmpegBin == "" {
		return fmt.Errorf("heic: ffmpeg not available for HEIC conversion")
	}

	p, err := readPhoto(heicPath)
	if errors.Is(err, errNotHEIF) {
		logger.Log.Debug("heic: file has another format, ffmpeg detects it", "input", heicPath)
		return convertDirectly(ffmpegBin, heicPath, jpegPath, maxPixels)
	}
	if err != nil {
		// FFmpeg may still return something, but it could be a single tile. No photo is
		// better than a wrong one, because photos are compared by these images.
		return fmt.Errorf("heic: cannot read %s: %w", heicPath, err)
	}

	logger.Log.Debug("heic: decoding photo", "input", heicPath, "columns", p.columns, "rows", p.rows,
		"width", p.width, "height", p.height, "filters", p.filters)
	if p.stream == nil {
		err = convertDirectly(ffmpegBin, heicPath, jpegPath, p.tilePixels)
	} else {
		err = joinTiles(ffmpegBin, p, jpegPath)
	}
	if err != nil {
		return err
	}
	return checkSize(jpegPath, p)
}

func joinTiles(ffmpegBin string, p *photo, jpegPath string) error {
	if p.columns*p.rows == 1 {
		// Counting would take memory for more copies of the picture, and FFmpeg fails if
		// there is none.
		_, err := execFFmpeg(ffmpegBin, p.stream, p.tilePixels, "-f", "hevc", "-i", "pipe:0",
			"-vf", strings.Join(p.filters, ","), "-frames:v", "1", "-q:v", "2", "-update", "1", "-y", jpegPath)
		return err
	}
	filters := append([]string{fmt.Sprintf("tile=%dx%d", p.columns, p.rows)}, p.filters...)
	// FFmpeg moves the following tiles up if it cannot decode one, and reports success.
	// The second output has a line for each decoded tile, so that they can be counted.
	out, err := execFFmpeg(ffmpegBin, p.stream, p.tilePixels, "-f", "hevc", "-i", "pipe:0",
		"-filter_complex", "[0:v]split[tiles][count];[tiles]"+strings.Join(filters, ",")+"[photo]",
		"-map", "[photo]", "-frames:v", "1", "-q:v", "2", "-update", "1", "-y", jpegPath,
		"-map", "[count]", "-f", "framecrc", "pipe:1")
	if err != nil {
		return err
	}
	decoded := 0
	for line := range strings.Lines(string(out)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			decoded++
		}
	}
	if want := p.columns * p.rows; decoded != want {
		return fmt.Errorf("heic: only %d of %d tiles can be decoded", decoded, want)
	}
	return nil
}

// checkSize makes sure that the result is the whole photo.
func checkSize(jpegPath string, p *photo) error {
	f, err := os.Open(jpegPath)
	if err != nil {
		return fmt.Errorf("heic: cannot open converted photo: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	got, err := jpeg.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("heic: cannot read converted photo: %w", err)
	}
	if got.Width != p.width || got.Height != p.height {
		return fmt.Errorf("heic: converted photo is %dx%d instead of %dx%d", got.Width, got.Height, p.width, p.height)
	}
	return nil
}

// convertDirectly leaves the reading of the file to FFmpeg.
func convertDirectly(ffmpegBin, inputPath, jpegPath string, pixels int) error {
	_, err := execFFmpeg(ffmpegBin, nil, pixels, "-i", inputPath, "-frames:v", "1", "-q:v", "2", "-update", "1", "-y", jpegPath)
	return err
}

// execFFmpeg returns what FFmpeg writes to its standard output. Pictures in the input
// with more than the given number of pixels are not decoded.
func execFFmpeg(ffmpegBin string, input []byte, pixels int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// The size in the picture data can be far above the one in the file structure, and
	// every thread needs memory for a whole picture.
	args = append([]string{"-v", "error", "-xerror", "-max_pixels", strconv.Itoa(pixels), "-threads", "2"}, args...)
	cmd := hiddenexec.CommandContext(ctx, ffmpegBin, args...) // #nosec G204 -- ffmpegBin is resolved internally, not user input
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg failed: %w (output: %s)", err, stderr.String())
	}
	return stdout.Bytes(), nil
}
