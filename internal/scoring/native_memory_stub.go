//go:build windows

package scoring

// returnFreedMemory does nothing on Windows, where no models are loaded.
func returnFreedMemory() {}
