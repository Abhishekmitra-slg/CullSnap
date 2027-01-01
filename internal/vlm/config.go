package vlm

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Config KV key constants for the SQLite app_config table.
const (
	ConfigKeyModelName          = "vlm_model_name"
	ConfigKeyModelVariant       = "vlm_model_variant"
	ConfigKeyBackend            = "vlm_backend"
	ConfigKeyKeepAlive          = "vlm_keep_alive"
	ConfigKeyCustomInstructions = "vlm_custom_instructions"
	ConfigKeySetupComplete      = "vlm_setup_complete"

	// MaxCustomInstructionsLen is the maximum number of characters allowed in custom instructions.
	MaxCustomInstructionsLen = 2000

	// MaxLocalInstructionsBytes is how much of the instructions the engine on this
	// computer gets. Its context has 4096 tokens for five pictures, CullSnap's
	// text, the person's and the answer. A token is never less than a byte, so this
	// many bytes fit in any language. 2,000 characters do not: measured with the
	// E2B model, they are 391 tokens of English and up to 8,000 of rare script.
	MaxLocalInstructionsBytes = 2000
)

// ManagerConfig holds runtime configuration for the VLM manager.
type ManagerConfig struct {
	KeepAlive        bool
	IdleTimeout      time.Duration
	MaxRestarts      int
	RestartBackoff   time.Duration
	ModelName        string
	PreferredBackend string
}

// DefaultManagerConfig returns a ManagerConfig populated with safe defaults.
func DefaultManagerConfig() ManagerConfig {
	return ManagerConfig{
		KeepAlive:        false,
		IdleTimeout:      5 * time.Minute,
		MaxRestarts:      3,
		RestartBackoff:   2 * time.Second,
		ModelName:        "",
		PreferredBackend: "auto",
	}
}

// sanitizePrefixes lists line prefixes that are rejected from custom instructions
// to prevent prompt injection attempts.
var sanitizePrefixes = []string{
	"System:",
	"Assistant:",
	"User:",
	"Respond with:",
	"{",
	"}",
}

// SanitizeCustomInstructions removes potentially dangerous lines from user-supplied
// custom instructions and enforces the MaxCustomInstructionsLen limit.
//
// Lines are rejected if they start with one of sanitizePrefixes.
// The result is trimmed and truncated to MaxCustomInstructionsLen runes.
func SanitizeCustomInstructions(input string) string {
	kept, _ := FilterCustomInstructions(input)
	return kept
}

// FilterCustomInstructions is SanitizeCustomInstructions that also returns the
// lines it left out, so that the person can be told.
func FilterCustomInstructions(input string) (kept string, dropped []string) {
	var lines []string
	for _, line := range strings.Split(input, "\n") {
		trimmed := strings.TrimSpace(line)
		if slices.ContainsFunc(sanitizePrefixes, func(prefix string) bool { return strings.HasPrefix(trimmed, prefix) }) {
			dropped = append(dropped, trimmed)
			continue
		}
		lines = append(lines, line)
	}

	kept = strings.TrimSpace(strings.Join(lines, "\n"))
	if runes := []rune(kept); len(runes) > MaxCustomInstructionsLen {
		kept = string(runes[:MaxCustomInstructionsLen])
	}
	return kept, dropped
}

// LocalInstructions returns the part of the instructions that the engine on this
// computer gets: the start, cut between characters at MaxLocalInstructionsBytes.
func LocalInstructions(sanitized string) string {
	if len(sanitized) <= MaxLocalInstructionsBytes {
		return sanitized
	}
	end := MaxLocalInstructionsBytes
	for end > 0 && !utf8.RuneStart(sanitized[end]) {
		end--
	}
	return sanitized[:end]
}

// HashCustomInstructions returns a short deterministic hash used to key cached
// VLM results against the user's current custom instructions. Empty input
// returns an empty string sentinel ("no custom instructions").
//
// The hash is a hex prefix of SHA-256; 16 characters (64 bits) is plenty to
// avoid collisions across a single user's edits while staying compact in DB.
// Callers must pass ALREADY-SANITIZED input so the hash never depends on
// later sanitizer rule changes rewriting what the user typed.
func HashCustomInstructions(sanitized string) string {
	if sanitized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(sanitized))
	return hex.EncodeToString(sum[:8])
}
