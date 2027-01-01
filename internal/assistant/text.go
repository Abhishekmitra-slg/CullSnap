package assistant

import (
	"strings"
	"sync"
	"time"
)

// textEvery is how often at most the window is sent more text, so that a fast
// answer renders neither the grid nor the photo again and again.
const textEvery = 50 * time.Millisecond

// textBatch collects the text of an answer and sends it in pieces.
type textBatch struct {
	emit func(event string, payload any)

	mu      sync.Mutex
	turn    int
	waiting strings.Builder
	timer   *time.Timer
}

func newTextBatch(emit func(string, any)) *textBatch { return &textBatch{emit: emit} }

func (b *textBatch) start(turn int) {
	b.flush()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.turn = turn
}

func (b *textBatch) add(chunk string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.waiting.WriteString(chunk)
	if b.timer == nil {
		b.timer = time.AfterFunc(textEvery, b.flush)
	}
}

// flush sends what waits. It holds the lock while it sends, so that pieces keep
// their order.
func (b *textBatch) flush() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if b.waiting.Len() == 0 {
		return
	}
	b.emit(EventText, TextEvent{Turn: b.turn, Text: b.waiting.String()})
	b.waiting.Reset()
}
