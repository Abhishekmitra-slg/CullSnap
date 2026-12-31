package scoring

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// explainLoadError names the usual reason why ONNX Runtime does not load on
// Windows. It needs Microsoft's Visual C++ libraries, which a fresh Windows does
// not have, and CullSnap does not install system components itself.
func explainLoadError(err error) error {
	if errors.Is(err, windows.ERROR_MOD_NOT_FOUND) {
		return fmt.Errorf("%w: %w", errNoVCRuntime, err)
	}
	return err
}

// visualCError is an error that the app shows to the user as it is.
type visualCError struct{}

// Error returns the message of the error.
func (e visualCError) Error() string { return e.UserMessage() }

// UserMessage returns what the user can do about the error.
func (visualCError) UserMessage() string {
	return "AI analysis needs the Microsoft Visual C++ Redistributable (x64). " +
		"Install it from https://aka.ms/vs/17/release/vc_redist.x64.exe, then download the AI models again"
}

var errNoVCRuntime error = visualCError{}
