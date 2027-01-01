package secrets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewKey(t *testing.T) {
	tests := []struct {
		name, in, want string
		ok             bool
	}{
		{"plain", "sk-abc123", "sk-abc123", true},
		{"one byte", "a", "a", true},
		{"all printable punctuation", `!"#$%&'()*+,-./:;<=>?@[\]^_{|}~`, `!"#$%&'()*+,-./:;<=>?@[\]^_{|}~`, true},
		{"space around is trimmed", " \t sk-abc \r\n", "sk-abc", true},
		{"longest", strings.Repeat("k", 2000), strings.Repeat("k", 2000), true},
		{"too long", strings.Repeat("k", 2001), "", false},
		{"empty", "", "", false},
		{"only space", "  \n ", "", false},
		{"space inside", "sk abc", "", false},
		{"newline inside", "sk\nabc", "", false},
		{"control character", "sk\x00abc", "", false},
		{"delete character", "sk\x7fabc", "", false},
		{"not ASCII", "sk-äbc", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, err := NewKey(tt.in)
			if !tt.ok {
				require.ErrorIs(t, err, ErrInvalidKey)
				assert.True(t, key.IsZero())
				return
			}
			require.NoError(t, err)
			assert.False(t, key.IsZero())
			assert.Equal(t, tt.want, key.Reveal())
		})
	}
}

func TestKeyHint(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"eleven characters", "abcdefghijk", ""},
		{"twelve characters", "abcdefghijkl", "ijkl"},
		{"long", "sk-proj-0123456789WXYZ", "WXYZ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mustKey(t, tt.in).Hint())
		})
	}
	assert.Empty(t, Key{}.Hint())
	assert.Empty(t, Key{}.Reveal())
}

func TestKeyNeverShows(t *testing.T) {
	const value = "sk-SECRETSECRET-WXYZ"
	key := mustKey(t, value)
	type hidden struct{ key Key }
	type shown struct{ Key Key }

	leaks := func(t *testing.T, out string) {
		t.Helper()
		for _, part := range []string{"SECRET", "WXYZ", fmt.Sprintf("%x", "SECRET")} {
			assert.NotContains(t, out, part)
		}
	}
	values := map[string]any{"key": key, "pointer": &key, "unexported field": hidden{key}, "exported field": shown{key}}
	for name, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%p"} {
			t.Run(name+" "+verb, func(t *testing.T) { leaks(t, fmt.Sprintf(verb, v)) })
		}
		t.Run(name+" slog", func(t *testing.T) {
			var buf bytes.Buffer
			slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "value", v)
			slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "value", v)
			require.NotEmpty(t, buf.String())
			leaks(t, buf.String())
		})
		t.Run(name+" json", func(t *testing.T) {
			out, err := json.Marshal(v)
			leaks(t, string(out))
			if err != nil {
				leaks(t, err.Error())
			}
		})
	}

	_, err := json.Marshal(key)
	require.Error(t, err)
	_, err = key.MarshalText()
	require.Error(t, err)
	assert.Equal(t, "[key]", key.String())
	assert.Equal(t, "[key]", key.GoString())
}

func mustKey(t *testing.T, value string) Key {
	t.Helper()
	key, err := NewKey(value)
	require.NoError(t, err)
	return key
}
