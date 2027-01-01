package llm

import (
	"bytes"
	"encoding/json"
	"strings"
)

// What an adapter keeps of an answer is sent back, and paid for, with every later
// request of a conversation, so it is bounded and must not hold the key.
const (
	// MaxExtra bounds what is kept of a provider's own fields.
	MaxExtra = 256 << 10
	// maxID bounds the id of a call.
	maxID = 128
)

// HoldsKey reports whether the key is in JSON, as written or as it is read: a
// server can write it with escapes, in a value or in a name.
func (r *Reply) HoldsKey(raw []byte) bool {
	if r.Scrub(string(raw)) != string(raw) {
		return true
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err != nil {
			return false // the end, or no JSON: then the text above is all there is
		}
		if s, ok := token.(string); ok && r.Scrub(s) != s {
			return true
		}
	}
}

// UsableID reports whether the id of a call can be sent back as it is.
func (r *Reply) UsableID(id string) bool {
	return len(id) <= maxID && r.Scrub(id) == id &&
		strings.IndexFunc(id, func(c rune) bool { return c < ' ' || c > '~' }) < 0
}
