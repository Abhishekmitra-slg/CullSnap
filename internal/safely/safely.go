// Package safely turns panics into errors, because a panic in any goroutine that
// nothing recovers ends the whole app.
package safely

import (
	"cullsnap/internal/logger"
	"fmt"
	"runtime/debug"
)

// Do runs fn and returns its error. If fn panics, the panic is logged with its
// stack and returned as an error, so that one broken item fails on its own.
// what names the work for the log and the error.
func Do(what string, fn func() error) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			if logger.Log != nil {
				logger.Log.Error("recovered from panic", "what", what, "panic", rec, "stack", string(debug.Stack()))
			}
			err = fmt.Errorf("%s: panic: %v", what, rec)
		}
	}()
	return fn()
}
