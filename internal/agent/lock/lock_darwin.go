package lock

import "os"

// sandbox is marked as outdated by Apple for years, and is still there and used
// by other programs. The conformance job tries it on every new macOS image.
const sandbox = "/usr/bin/sandbox-exec"

// NoLocalSockets is false: the lock lets the program reach the tools' socket.
const NoLocalSockets = false

// Supported reports whether this system has a lock, so that a program which
// has to be locked in is not started when the lock can't be had.
func Supported() bool { return true }

// Available reports whether this computer can lock a program in.
func Available() bool {
	info, err := os.Stat(sandbox)
	return err == nil && info.Mode().IsRegular()
}

// Command returns the program and arguments that start path inside the lock. It
// fails where a folder of the rules is not there: nothing starts unlocked.
func Command(rules Rules, path string, args []string) (string, []string, error) {
	return command(sandbox, rules, path, args)
}

// Main is the part of CullSnap that locks itself and becomes another program.
// macOS has a program of its own for that.
func Main([]string) (code int, ran bool) { return 0, false }
