package filemove

import (
	"cullsnap/internal/logger"
	"time"
)

// Bounds for waiting until another program closes a file, about 0.3 seconds in total.
// Longer waits would add up if every photo in a folder fails.
const (
	busyRetries   = 5
	busyFirstWait = 10 * time.Millisecond
)

// Tests replace this to simulate a busy file on every system.
var isBusy = isBusyError

// retryWhileBusy repeats operation while another program has the file open. Windows
// then refuses to replace or delete it. Virus scanners and the search index open new
// files for a moment, so without this a move can fail for no lasting reason.
func retryWhileBusy(operation func() error) error {
	wait := busyFirstWait
	for retry := 1; ; retry++ {
		err := operation()
		if err == nil || !isBusy(err) || retry > busyRetries {
			return err
		}
		if logger.Log != nil {
			logger.Log.Debug("filemove: file is busy, trying again", "retry", retry, "wait", wait, "error", err)
		}
		time.Sleep(wait)
		wait *= 2
	}
}

// RetryWhileBusy repeats operation while another program has the file open, for
// callers that replace a file in a user's folder themselves.
func RetryWhileBusy(operation func() error) error {
	return retryWhileBusy(operation)
}
