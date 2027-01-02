//go:build !linux && !darwin

package proc

// tryTerminal is tried where a test can make a terminal of its own.
func tryTerminal() {}
