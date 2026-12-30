package video

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"cullsnap/internal/provision"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func keepToolPaths(t *testing.T) {
	t.Helper()
	originalFFmpeg, originalFFprobe := ffmpegPath, ffprobePath
	t.Cleanup(func() { ffmpegPath, ffprobePath = originalFFmpeg, originalFFprobe })
}

func TestFFmpegPlatforms_Pinned(t *testing.T) {
	seen := map[string]string{}
	for platform, tools := range ffmpegPlatforms {
		for _, b := range []provision.Binary{tools.ffmpeg, tools.ffprobe} {
			assert.Regexp(t, `^https://github\.com/.+\.gz$`, b.URL, platform)
			assert.Regexp(t, `^[0-9a-f]{64}$`, b.SHA256, platform)
			assert.Empty(t, seen[b.SHA256], "%s has the same hash as %s", b.URL, seen[b.SHA256])
			seen[b.SHA256] = b.URL
		}
	}
	for _, platform := range []string{"darwin/arm64", "darwin/amd64", "linux/amd64", "windows/amd64"} {
		assert.Contains(t, ffmpegPlatforms, platform)
	}
}

// toolServing returns a tool pinned to "genuine" whose download holds content.
func toolServing(t *testing.T, content string) provision.Binary {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, err := w.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)

	sum := sha256.Sum256([]byte("genuine"))
	tool := gzTool("", hex.EncodeToString(sum[:]))
	tool.URL = srv.URL
	return tool
}

func TestInitTools_OnlyEnablesVerifiedTools(t *testing.T) {
	tests := []struct {
		name            string
		ffmpeg, ffprobe string
		wantFFmpeg      bool
		wantFFprobe     bool
	}{
		{"both genuine", "genuine", "genuine", true, true},
		{"ffmpeg tampered", "malware", "genuine", false, true},
		{"ffprobe tampered", "genuine", "malware", true, false},
		{"both tampered", "malware", "malware", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keepToolPaths(t)
			ffmpegPath, ffprobePath = "stale", "stale"

			err := initTools(t.TempDir(), ffmpegTools{
				ffmpeg:  toolServing(t, tt.ffmpeg),
				ffprobe: toolServing(t, tt.ffprobe),
			})

			if tt.wantFFmpeg {
				require.NoError(t, err)
				assert.FileExists(t, FFmpegPath())
			} else {
				require.ErrorIs(t, err, provision.ErrChecksumMismatch)
				assert.Empty(t, FFmpegPath())
				assert.Error(t, ExtractThumbnail("in.mp4", "out.jpg"))
				assert.Error(t, TrimVideo("in.mp4", "out.mp4", 0, 5))
				assert.Equal(t, "not installed", GetFFmpegVersion())
			}
			if tt.wantFFprobe {
				assert.FileExists(t, ffprobePath)
			} else {
				assert.Empty(t, ffprobePath)
				_, err := GetDuration("in.mp4")
				assert.Error(t, err)
			}
		})
	}
}

// TestInit_RealDownload checks every pin against the published files, then runs
// the build for this platform.
func TestInit_RealDownload(t *testing.T) {
	if os.Getenv("CULLSNAP_TEST_DOWNLOADS") == "" {
		t.Skip("set CULLSNAP_TEST_DOWNLOADS=1 to test real downloads")
	}
	keepToolPaths(t)

	t.Run("pins", func(t *testing.T) {
		for platform, tools := range ffmpegPlatforms {
			for name, tool := range map[string]provision.Binary{"ffmpeg": tools.ffmpeg, "ffprobe": tools.ffprobe} {
				t.Run(platform+"/"+name, func(t *testing.T) {
					t.Parallel()
					assert.NoError(t, provision.Ensure(context.Background(), filepath.Join(t.TempDir(), name), tool))
				})
			}
		}
	})

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	require.NoError(t, Init(filepath.Join(home, ".cullsnap")))
	version := GetFFmpegVersion()
	require.NotEqual(t, "not installed", version, "verified ffmpeg does not run")
	require.NotEmpty(t, ffprobePath)

	// An altered copy, such as one from a version that did not verify, is replaced.
	require.NoError(t, os.WriteFile(ffmpegPath, []byte("altered"), 0o755))
	require.NoError(t, Init(filepath.Join(home, ".cullsnap")))
	assert.Equal(t, version, GetFFmpegVersion())
}
