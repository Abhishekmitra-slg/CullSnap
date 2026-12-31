package scoring

import "runtime/debug"

// returnFreedMemory gives memory that is no longer used back to the system.
// Windows returns the large blocks of the C library by itself, so only Go's own
// memory is left to hand back.
func returnFreedMemory() { debug.FreeOSMemory() }
