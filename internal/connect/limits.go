package connect

import "time"

// What one connection may do within an hour, and at once. A program that went
// wrong stops here, long before it has worked through a person's folders.
const (
	callsPerHour    = 3_000
	picturesPerHour = 1_000
	// marksPerHour counts files, as the database does: both of a RAW and its JPEG.
	marksPerHour = 10_000
	callsAtOnce  = 4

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
		// A minute in the future is left by a clock that was set back since.
		if age := minute - s.minute; age >= 0 && age < int64(len(h.slots)) {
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

// giveBack returns room to the minute of at, where it was taken. Once that
// minute is older than an hour it no longer counts, and there is nothing to give.
func (h *lastHour) giveBack(at time.Time, n int) {
	minute := at.Unix() / 60
	if slot := &h.slots[minute%int64(len(h.slots))]; slot.minute == minute {
		slot.n -= n
	}
}

// add counts n in the minute of now.
func (h *lastHour) add(now time.Time, n int) {
	minute := now.Unix() / 60
	slot := &h.slots[minute%int64(len(h.slots))]
	if slot.minute != minute {
		slot.minute, slot.n = minute, 0
	}
	slot.n += n
}
