package storage

import (
	"fmt"
	"strings"
	"time"
)

// storedTime reads a time that was written from a time.Time. The driver stores it as
// time.String prints it, for example "2026-01-02 15:04:05 +0545 +0545", and cannot
// read it back where the time zone has no abbreviation, as in Nepal or Iran: there
// the abbreviation is the offset again. The offset alone says which moment it was,
// so the rows that released versions wrote are read as they are.
type storedTime struct{ into *time.Time }

// Scan implements sql.Scanner.
func (s storedTime) Scan(value any) error {
	switch v := value.(type) {
	case time.Time:
		*s.into = v
		return nil
	case string:
		// Date, time and offset. The abbreviation and a monotonic reading may follow.
		fields := strings.Fields(v)
		if len(fields) >= 3 {
			t, err := time.Parse("2006-01-02 15:04:05.999999999 -0700", strings.Join(fields[:3], " "))
			if err == nil {
				*s.into = t
				return nil
			}
		}
		return fmt.Errorf("failed to read %q as a time", v)
	default:
		return fmt.Errorf("failed to read a %T as a time", value)
	}
}
