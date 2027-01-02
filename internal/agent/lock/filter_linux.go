package lock

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// architectures are the ones whose system calls the filter knows.
var architectures = map[string]uint32{"amd64": unix.AUDIT_ARCH_X86_64, "arm64": unix.AUDIT_ARCH_AARCH64}

// filter keeps this thread, and what it turns into, from sockets that reach
// other programs of this computer. Landlock can't stop a socket of a file before
// its version 9, and on a desktop D-Bus runs a command for whoever asks.
//
// A socket can only be made for the internet and for netlink, which says what
// networks there are. A pair may be a stream or keep its messages apart, which
// is how Rust starts programs; a pair of datagram sockets could be pointed at
// another program's socket afterwards.
func filter() error {
	arch, known := architectures[runtime.GOARCH]
	if !known {
		return fmt.Errorf("no filter of system calls for %s", runtime.GOARCH)
	}
	const (
		load  = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		equal = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		atLst = unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K
		mask  = unix.BPF_ALU | unix.BPF_AND | unix.BPF_K
		ret   = unix.BPF_RET | unix.BPF_K

		// Offsets in struct seccomp_data; both processors are little endian.
		number, archAt, first, second = 0, 4, 16, 24

		// x32 marks the other numbers that amd64 has for the same calls.
		x32 = 0x40000000

		allow  = unix.SECCOMP_RET_ALLOW
		kill   = unix.SECCOMP_RET_KILL_PROCESS
		denied = unix.SECCOMP_RET_ERRNO | uint32(unix.EACCES)
		absent = unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)
	)
	// Jt and Jf say how many instructions are skipped.
	instructions := []unix.SockFilter{
		{Code: load, K: archAt},
		{Code: equal, Jt: 1, K: arch},
		{Code: ret, K: kill},
		{Code: load, K: number},
		{Code: atLst, Jf: 1, K: x32},
		{Code: ret, K: absent},
		// io_uring makes sockets past a filter of system calls.
		{Code: equal, Jf: 1, K: unix.SYS_IO_URING_SETUP},
		{Code: ret, K: absent},

		{Code: equal, Jf: 5, K: unix.SYS_SOCKET},
		{Code: load, K: first},
		{Code: equal, Jt: 2, K: unix.AF_INET},
		{Code: equal, Jt: 1, K: unix.AF_INET6},
		{Code: equal, Jf: 6, K: unix.AF_NETLINK},
		{Code: ret, K: allow},

		{Code: equal, Jf: 5, K: unix.SYS_SOCKETPAIR},
		{Code: load, K: second},
		{Code: mask, K: 0xf}, // without the flags
		{Code: equal, Jt: 2, K: unix.SOCK_STREAM},
		{Code: equal, Jt: 1, K: unix.SOCK_SEQPACKET},
		{Code: ret, K: denied},
		{Code: ret, K: allow},
	}
	program := unix.SockFprog{Len: uint16(len(instructions)), Filter: &instructions[0]}
	err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&program)), 0, 0) //nolint:gosec // The system's way to pass it.
	if err != nil {
		return fmt.Errorf("failed to filter the system calls: %w", err)
	}
	return nil
}
