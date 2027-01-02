package pipe

import (
	"bytes"
	"encoding/json"
	"sync"
)

// pending knows which calls have no answer yet, from the messages that go
// through: a script writes its calls and closes its end at once, and the pipe
// must neither end before the answers nor end without saying that some are
// missing. Each message is one line of JSON-RPC.
type pending struct {
	mu      sync.Mutex
	ids     map[string]bool
	changed chan struct{} // holds a value after an answer
}

func newPending() *pending {
	return &pending{ids: map[string]bool{}, changed: make(chan struct{}, 1)}
}

func (p *pending) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.ids)
}

// note looks at one message. sent says that the program wrote it.
func (p *pending) note(line []byte, sent bool) {
	var message struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			RequestID json.RawMessage `json:"requestId"`
		} `json:"params"`
	}
	// What is no message is for the app to refuse, and gets no answer.
	if json.Unmarshal(line, &message) != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case sent && message.Method == "notifications/cancelled":
		delete(p.ids, string(message.Params.RequestID))
	case sent && message.Method != "" && message.ID != nil:
		p.ids[string(message.ID)] = true
	case !sent && message.Method == "":
		delete(p.ids, string(message.ID))
	default:
		return
	}
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// lines passes on each whole line written to it to note.
type lines struct {
	rest []byte
	note func(line []byte)
}

func (l *lines) Write(p []byte) (int, error) {
	written := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			l.rest = append(l.rest, p...)
			return written, nil
		}
		l.note(append(l.rest, p[:i]...))
		l.rest, p = l.rest[:0], p[i+1:]
	}
}
