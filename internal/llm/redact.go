package llm

import (
	"strings"
	"unicode"
)

const (
	redacted = "[key]"
	// secretRun is the shortest part of a secret that is removed from a text,
	// codeRun from a code or a name.
	secretRun = 8
	codeRun   = 6
	// maxDetail is the most characters of the provider's words that are kept.
	maxDetail = 300
	maxName   = 64
)

// redactor removes the secrets of one request from what the server sends back: a
// server can echo the key.
type redactor struct{ secrets []func() string }

func (r *redactor) add(secret string) {
	if secret != "" {
		r.secrets = append(r.secrets, func() string { return secret })
	}
}

// long keeps the secrets of at least secretRun characters.
func (r redactor) long() redactor {
	var out redactor
	for _, reveal := range r.secrets {
		if len(reveal()) >= secretRun {
			out.secrets = append(out.secrets, reveal)
		}
	}
	return out
}

// text replaces every secret, and every part of one that is at least secretRun
// long, by a placeholder.
func (r redactor) text(s string) string {
	for _, reveal := range r.secrets {
		secret := reveal()
		s = strings.ReplaceAll(s, secret, redacted)
		if len(secret) > secretRun {
			s = removeRuns(s, secret)
		}
	}
	return s
}

func removeRuns(s, secret string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		n := 0
		if i+secretRun <= len(s) && strings.Contains(secret, s[i:i+secretRun]) {
			n = secretRun
			for i+n < len(s) && strings.Contains(secret, s[i:i+n+1]) {
				n++
			}
		}
		if n > 0 {
			b.WriteString(redacted)
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// detail prepares the provider's words for the test dialog: no key, no masked
// form of one, no control characters, at most maxDetail characters.
func (r redactor) detail(s string) string {
	// Bounded first, so that a huge message costs little.
	if len(s) > 16*maxDetail {
		s = s[:16*maxDetail]
	}
	words := strings.FieldsFunc(s, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) })
	for i, w := range words {
		if strings.Contains(w, "**") {
			words[i] = redacted
		}
	}
	out := []rune(strings.ToValidUTF8(r.text(strings.Join(words, " ")), "�"))
	if len(out) > maxDetail {
		out = out[:maxDetail]
	}
	return string(out)
}

// name returns a provider's code or parameter name if it is harmless: of the
// alphabet [A-Za-z0-9_.-], at most 64 long and without a part of a secret.
func (r redactor) name(s string) string {
	if s == "" || len(s) > maxName {
		return ""
	}
	for _, c := range []byte(s) {
		isAlnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !isAlnum && c != '_' && c != '.' && c != '-' {
			return ""
		}
	}
	for _, reveal := range r.secrets {
		secret := reveal()
		if len(s) >= 4 && strings.Contains(secret, s) || strings.Contains(s, secret) {
			return ""
		}
		for i := 0; i+codeRun <= len(s); i++ {
			if strings.Contains(secret, s[i:i+codeRun]) {
				return ""
			}
		}
	}
	return s
}
