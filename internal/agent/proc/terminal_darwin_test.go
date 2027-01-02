package proc

import (
	"bytes"
	"os"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// openTerminal makes a terminal of the test's own.
func openTerminal(t *testing.T) (master, terminal *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	require.NoError(t, err)
	var name [128]byte
	for _, call := range []struct {
		request uint
		value   uintptr
	}{{unix.TIOCPTYGRANT, 0}, {unix.TIOCPTYUNLK, 0}, {unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))}} {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), uintptr(call.request), call.value) //nolint:staticcheck // Only this makes a terminal without cgo.
		require.Zero(t, errno)
	}
	end := bytes.IndexByte(name[:], 0)
	require.Positive(t, end)
	terminal, err = os.OpenFile(string(name[:end]), os.O_RDWR|unix.O_NOCTTY, 0)
	require.NoError(t, err)
	return master, terminal
}
