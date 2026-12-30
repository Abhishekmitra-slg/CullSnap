package app

import (
	"cullsnap/internal/logger"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanFrontendText(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		limit int
		want  string
	}{
		{"short text is kept", "boom", 10, "boom"},
		{"long text is cut", "abcdef", 3, "abc"},
		{"a character is not cut in half", "aé", 2, "a"},
		{
			"the media secret is removed",
			`failed to load "http://127.0.0.1:1234/media?token=abc123&path=%2Fa.jpg"`,
			200,
			`failed to load "http://127.0.0.1:1234/media?token=[removed]&path=%2Fa.jpg"`,
		},
		{"the secret is removed before the cut", "token=abcdefghijklmnop", 16, "token=[removed]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cleanFrontendText(tt.text, tt.limit)
			assert.Equal(t, tt.want, got)
			assert.True(t, utf8.ValidString(got))
		})
	}
}

func TestLogFrontendErrorWritesToTheLog(t *testing.T) {
	// Write to memory: the logger keeps a file open, so Windows could not delete one.
	var written bytes.Buffer
	previous := logger.Log
	logger.Log = slog.New(slog.NewJSONHandler(&written, nil))
	t.Cleanup(func() { logger.Log = previous })

	(&App{}).LogFrontendError("render", "bad photo data?token=secret1", strings.Repeat("x", maxFrontendStack+100))

	assert.Contains(t, written.String(), `"source":"render"`)
	assert.Contains(t, written.String(), "bad photo data?token=[removed]")
	assert.NotContains(t, written.String(), "secret1")
	assert.NotContains(t, written.String(), strings.Repeat("x", maxFrontendStack+1))
}
