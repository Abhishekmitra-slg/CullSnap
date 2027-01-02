//go:build !darwin && !linux

package lock

import "errors"

// NoLocalSockets is false where there is no lock.
const NoLocalSockets = false

// Supported reports whether this system has a lock.
func Supported() bool { return false }

// Available reports whether this computer can lock a program in.
func Available() bool { return false }

// Command fails: there is no lock on this system yet, and nothing that was to
// be locked may start without one.
func Command(Rules, string, []string) (string, []string, error) {
	return "", nil, errors.New("this system has no lock for a program")
}

// Main is the part of CullSnap that locks itself and becomes another program.
// No system but Linux needs it.
func Main([]string) (code int, ran bool) { return 0, false }
