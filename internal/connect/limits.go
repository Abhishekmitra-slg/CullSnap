package connect

import "time"

// What one connection may do within an hour, and at once. A program that went
// wrong stops here, long before it has worked through a person's folders.
const (
	callsPerHour    = 3_000
	picturesPerHour = 1_000
	marksPerHour    = 10_000
	callsAtOnce     = 4

	// picturesPerCall is what photo.view answers with at most.
	picturesPerCall = 4
)

// lastHour counts what happened in the hour before now, to the minute.
type lastHour struct {
	slots [60]struct {
		minute int64
		n      int
	}
}

func (h *lastHour) sum(now time.Time) int {
	minute, total := now.Unix()/60, 0
	for i := range h.slots {
		s := &h.slots[i]
		if minute-s.minute < int64(len(h.slots)) {
			total += s.n
		}
	}
	return total
}

// take adds n if the hour still has room for it.
func (h *lastHour) take(now time.Time, n, limit int) bool {
	if n > limit-h.sum(now) {
		return false
	}
	h.add(now, n)
	return true
}

// add counts n in the minute of now. A negative n gives room back.
func (h *lastHour) add(now time.Time, n int) {
	minute := now.Unix() / 60
	slot := &h.slots[minute%int64(len(h.slots))]
	if slot.minute != minute {
		slot.minute, slot.n = minute, 0
	}
	slot.n += n
}
