package budget

import "time"

// SetClock replaces the clock that gives a reservation its month.
func SetClock(r *Run, now func() time.Time) { r.now = now }
