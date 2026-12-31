// Package secrets keeps the API keys that people enter for AI providers. A key is
// only ever in the system's keychain or in memory.
package secrets

import (
	"errors"
	"strings"
)

const (
	maxKeyBytes = 2000
	hintLength  = 4
	// minHintedKey is the shortest key of which the end may be shown: of a shorter
	// one, four characters would give away too much.
	minHintedKey = 12
	redacted     = "[key]"
)

// ErrInvalidKey is returned for text that cannot be an API key. It never repeats
// the text.
var ErrInvalidKey = errors.New("secrets: a key is 1 to 2000 printable characters without spaces")

var errNotEncodable = errors.New("secrets: a key cannot be encoded")

// Key is a provider's API key. Its value can't be printed, logged or encoded by
// accident: the field is a function, and every encoder refuses.
type Key struct{ reveal func() string }

// NewKey takes what a person typed or pasted, without the space around it.
func NewKey(value string) (Key, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxKeyBytes {
		return Key{}, ErrInvalidKey
	}
	for i := range len(value) {
		if value[i] <= ' ' || value[i] > '~' {
			return Key{}, ErrInvalidKey
		}
	}
	return Key{reveal: func() string { return value }}, nil
}

// IsZero reports whether k holds no key.
func (k Key) IsZero() bool { return k.reveal == nil }

// Hint returns the last 4 characters, by which a person can tell keys apart, or ""
// for a key under 12 characters.
func (k Key) Hint() string {
	value := k.Reveal()
	if len(value) < minHintedKey {
		return ""
	}
	return value[len(value)-hintLength:]
}

// Reveal returns the key itself, "" for the zero Key. Only the code of an adapter
// that authorizes a request may call it.
func (k Key) Reveal() string {
	if k.reveal == nil {
		return ""
	}
	return k.reveal()
}

// String returns a placeholder.
func (Key) String() string { return redacted }

// GoString returns a placeholder.
func (Key) GoString() string { return redacted }

// MarshalJSON always fails.
func (Key) MarshalJSON() ([]byte, error) { return nil, errNotEncodable }

// MarshalText always fails.
func (Key) MarshalText() ([]byte, error) { return nil, errNotEncodable }
