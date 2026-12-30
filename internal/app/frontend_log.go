package app

import (
	"cullsnap/internal/logger"
	"regexp"
	"strings"
)

// Limits for one report from the interface, so that a huge message cannot fill the log.
const (
	maxFrontendSource  = 64
	maxFrontendMessage = 2048
	maxFrontendStack   = 8192
)

// mediaToken matches the secret in an address of the media server.
var mediaToken = regexp.MustCompile(`token=[^&\s"'()]+`)

// LogFrontendError writes an error of the interface to the log file. Without it the error
// only reaches the console of the webview, which users cannot open, so "Open log" would
// not show why the interface failed.
func (a *App) LogFrontendError(source, message, stack string) {
	logger.Log.Error("interface error",
		"source", cleanFrontendText(source, maxFrontendSource),
		"message", cleanFrontendText(message, maxFrontendMessage),
		"stack", cleanFrontendText(stack, maxFrontendStack))
}

// cleanFrontendText removes the media server secret, which addresses in an error can
// carry, and then shortens the text to at most limit bytes. The order matters: cutting
// first could leave part of a secret that no longer matches.
func cleanFrontendText(text string, limit int) string {
	text = mediaToken.ReplaceAllString(text, "token=[removed]")
	if len(text) <= limit {
		return text
	}
	// The cut can fall inside a character.
	return strings.ToValidUTF8(text[:limit], "")
}
