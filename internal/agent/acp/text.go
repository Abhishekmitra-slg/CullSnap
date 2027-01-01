package acp

import (
	"errors"
	"io"
	"strings"
	"sync"
	"unicode"
)

// Everything the agent writes is untrusted: it is cut and freed of control
// characters before it goes anywhere.

// clean drops control and invisible formatting characters, keeping line breaks
// and tabs.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, s)
}

// clip cuts a text to at most max bytes, on a rune's boundary.
func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "…"
}

// line is a short text of the agent's on one line, such as a title.
func line(s string) string {
	return clip(strings.Join(strings.Fields(clean(s)), " "), 300)
}

// maxModelID bounds the id of a model an agent offers.
const maxModelID = 200

// The limits of what one turn may send (design-agents.md 7.3).
const (
	maxTurnMessages = 50_000
)

// maxTurnBytes bounds what an agent may send in one turn. It is large because
// agents send the pictures they were shown back in their updates, some twice;
// nothing keeps the data. A variable, so that a test can reach it quickly.
var maxTurnBytes = 256 << 20

var errTooMuch = errors.New("the agent sent more than CullSnap accepts")

// meter ends the reading of an agent that sends without end.
type meter struct {
	r     io.Reader
	limit int // bytes of one turn; maxTurnBytes when the meter was made

	mu       sync.Mutex
	bytes    int
	messages int
	over     bool
}

func (m *meter) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bytes += n
	for _, b := range p[:n] {
		if b == '\n' {
			m.messages++
		}
	}
	if m.bytes > m.limit || m.messages > maxTurnMessages {
		m.over = true
		return 0, errTooMuch
	}
	return n, err
}

func (m *meter) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bytes, m.messages = 0, 0
}

func (m *meter) exceeded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.over
}

// ring keeps the end of the agent's error output.
type ring struct {
	mu   sync.Mutex
	data []byte
}

const (
	ringSize  = 64 << 10
	lastLines = 20
)

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(p)
	if len(p) > ringSize {
		p = p[len(p)-ringSize:]
	}
	r.data = append(r.data, p...)
	if len(r.data) > ringSize {
		r.data = append(r.data[:0], r.data[len(r.data)-ringSize:]...)
	}
	return n, nil
}

// tail returns the last lines, each cut short.
func (r *ring) tail() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := strings.Split(strings.TrimRight(string(r.data), "\n"), "\n")
	if len(lines) > lastLines {
		lines = lines[len(lines)-lastLines:]
	}
	for i := range lines {
		lines[i] = clip(clean(lines[i]), 300)
	}
	return lines
}
