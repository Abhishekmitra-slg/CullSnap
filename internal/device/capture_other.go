//go:build !darwin

package device

import (
	"context"
	"errors"
)

// OpenImageCapture only exists on macOS, where Image Capture does.
func OpenImageCapture(context.Context) error {
	return errors.New("this computer has no Image Capture, which is part of macOS")
}
