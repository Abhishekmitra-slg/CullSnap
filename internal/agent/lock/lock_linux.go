package lock

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Flag makes CullSnap lock itself and become the program named after it. The
// lock of Linux (Landlock) is one a process puts on itself, which its children
// and the program it turns into keep.
const Flag = "--agent-lock"

// NoLocalSockets says that a locked program can't use a socket of this computer
// that is not on the network, so its tools come over the loopback address.
const NoLocalSockets = true

// neededVersion is the first Landlock that can also stop a program from cutting
// a file short. Below it a photo outside the lock could still be emptied.
const neededVersion = 3

const (
	readAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	// fileAccess is what a rule about a single file may name.
	fileAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	allAccess = readAccess | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_REFER |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE
)

// readable and writable are the system's own paths, which any program needs.
// One that a system does not have is left out.
var (
	readable = []string{
		"/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/etc", "/proc", "/sys",
		// Of the devices only these: others are cameras, disks and other programs'
		// shared memory and terminals.
		"/dev/random", "/dev/urandom",
		// Where /etc/resolv.conf points to on many systems.
		"/run/systemd/resolve", "/run/resolvconf", "/run/NetworkManager",
	}
	writable = []string{"/dev/null", "/dev/zero", "/dev/full"}
)

func version() int {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(v)
}

// Supported reports whether this system has a lock. A kernel without one that
// is enough runs the program unlocked, and nothing says otherwise to the person.
func Supported() bool { return Available() }

// Available reports whether this computer can lock a program in.
func Available() bool {
	_, filtered := architectures[runtime.GOARCH]
	return filtered && version() >= neededVersion
}

// Command returns the program and arguments that start path inside the lock:
// CullSnap itself, which locks and then turns into path.
func Command(rules Rules, path string, args []string) (string, []string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", nil, fmt.Errorf("failed to find CullSnap's own program: %w", err)
	}
	encoded, err := json.Marshal(rules)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode the lock's rules: %w", err)
	}
	return self, append([]string{Flag, string(encoded), path}, args...), nil
}

// Main handles a start with Flag. It returns only if the lock or the program
// failed: then nothing has run, and never anything without the lock.
func Main(args []string) (code int, ran bool) {
	if len(args) < 4 || args[1] != Flag {
		return 0, false
	}
	// The lock holds for the thread that asks for it, which therefore has to be
	// the one that becomes the program.
	runtime.LockOSThread()
	var rules Rules
	err := json.Unmarshal([]byte(args[2]), &rules)
	if err == nil {
		err = restrict(rules)
	}
	if err == nil {
		err = syscall.Exec(args[3], args[3:], os.Environ()) //nolint:gosec // The agent's program, as CullSnap checked it.
	}
	fmt.Fprintln(os.Stderr, "cullsnap: the program was not started:", err)
	return 126, true
}

// restrict locks this thread to the rules, for good. It closes files, sockets
// of other programs (see filter), files that were open by accident and, with the
// files, what another program was started with (/proc/<pid>/environ; not for a
// CullSnap run as root). What stays open: the mode, times and attributes of a
// file whose path is known, other programs' arguments, and below Landlock 6
// signals to them.
func restrict(rules Rules) error {
	abi := version()
	if abi < neededVersion {
		return errors.New("this system's kernel is too old to lock a program in")
	}
	handled := uint64(allAccess)
	if abi >= 5 {
		handled |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled}
	size := unsafe.Sizeof(attr.Handled_access_fs)
	if abi >= 6 {
		// Nor may it reach a socket without a file, or signal a program, of
		// outside the lock.
		attr.Scoped = unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL
		size = unsafe.Offsetof(attr.Scoped) + unsafe.Sizeof(attr.Scoped)
	}
	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), size, 0) //nolint:gosec // The system's way to pass it.
	if errno != 0 {
		return fmt.Errorf("failed to make the lock: %w", errno)
	}
	defer func() { _ = unix.Close(int(ruleset)) }()

	for _, list := range []struct {
		paths    []string
		access   uint64
		required bool
	}{
		{readable, readAccess, false},
		{writable, handled &^ unix.LANDLOCK_ACCESS_FS_EXECUTE, false},
		{rules.Read, readAccess, true},
		{rules.Write, handled, true},
	} {
		for _, path := range list.paths {
			err := allow(int(ruleset), path, list.access&handled)
			if errors.Is(err, fs.ErrNotExist) && !list.required {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to let the program reach %s: %w", path, err)
			}
		}
	}
	// Without it the system refuses, and with it no program run from inside
	// can gain rights.
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("failed to give up new rights: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("failed to close the lock: %w", errno)
	}
	// The window's libraries open files that Go does not know of, and the
	// program would keep them.
	if err := unix.CloseRange(3, math.MaxUint32, unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return fmt.Errorf("failed to keep open files from the program: %w", err)
	}
	return filter()
}

func allow(ruleset int, path string, access uint64) error {
	file, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(file) }()
	var stat unix.Stat_t
	if err := unix.Fstat(file, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= fileAccess
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(file)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH,
		uintptr(unsafe.Pointer(&rule)), 0, 0, 0) //nolint:gosec // The system's way to pass it.
	if errno != 0 {
		return errno
	}
	return nil
}
