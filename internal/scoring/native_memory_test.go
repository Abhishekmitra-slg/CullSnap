//go:build !windows

package scoring

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTrimNativeHeap verifies that the function of the C library is found and can be
// called. Linux systems without glibc have no such function.
func TestTrimNativeHeap(t *testing.T) {
	if maps, err := os.ReadFile("/proc/self/maps"); runtime.GOOS == "linux" && (err != nil || strings.Contains(string(maps), "musl")) {
		t.Skip("needs glibc")
	}
	require.NoError(t, trimNativeHeap())
}
