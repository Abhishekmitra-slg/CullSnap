//go:build !windows

package scoring

import (
	"cullsnap/internal/logger"
	"fmt"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/ebitengine/purego"
)

// returnFreedMemory gives memory that is no longer used back to the system. Without it,
// the C library keeps most of what ONNX Runtime frees. Because each analysis loads the
// models again on other threads, that grew by hundreds of megabytes per analysis on
// Linux. Memory is all that is at stake here, so a failure is only logged.
func returnFreedMemory() {
	start := time.Now()
	debug.FreeOSMemory()
	if err := trimNativeHeap(); err != nil {
		logger.Log.Debug("scoring: native memory not returned to the system", "error", err)
		return
	}
	logger.Log.Debug("scoring: unused memory returned to the system", "took", time.Since(start))
}

// trimNativeHeap asks the C library to return its free memory.
func trimNativeHeap() error {
	var library, function string
	switch runtime.GOOS {
	case "linux":
		library, function = "libc.so.6", "malloc_trim" // glibc only
	case "darwin":
		library, function = "/usr/lib/libSystem.B.dylib", "malloc_zone_pressure_relief"
	default:
		return fmt.Errorf("not supported on %s", runtime.GOOS)
	}

	// The library is part of every process, so this only looks it up.
	handle, err := purego.Dlopen(library, purego.RTLD_NOW)
	if err != nil {
		return fmt.Errorf("open %s: %w", library, err)
	}
	address, err := purego.Dlsym(handle, function)
	if err != nil {
		return fmt.Errorf("find %s: %w", function, err)
	}

	if runtime.GOOS == "darwin" {
		var relieve func(zone, goal uintptr) uintptr
		purego.RegisterFunc(&relieve, address)
		relieve(0, 0) // all zones, as much as possible
		return nil
	}
	var trim func(pad uintptr) int32
	purego.RegisterFunc(&trim, address)
	trim(0) // keep nothing in reserve
	return nil
}
