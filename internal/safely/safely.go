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
			err = Error(what, rec)
		}
	}()
	return fn()
}

// Error logs a recovered panic with its stack and returns it as an error. It is for
// deferred functions, which have to call recover themselves.
func Error(what string, recovered any) error {
	if logger.Log != nil {
		logger.Log.Error("recovered from panic", "what", what, "panic", recovered, "stack", string(debug.Stack()))
	}
	return fmt.Errorf("%s: panic: %v", what, recovered)
}
