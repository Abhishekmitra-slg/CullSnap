//go:build !windows

package find

import (
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

// ownerOf is replaced in tests, which can't make files of other accounts.
var ownerOf = func(info fs.FileInfo) (uid, gid uint32, ok bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return stat.Uid, stat.Gid, true
}

// account is who asks, as far as the rule needs it.
type account struct {
	uid  int
	goos string
	// private says that a group is the person's own one, which only they are in.
	private func(gid uint32) bool
}

func currentAccount() account {
	return account{uid: os.Getuid(), goos: runtime.GOOS, private: privateGroup}
}

// privateGroup goes by the name, as Linux systems name a person's own group
// after them. A group that can't be looked up is not taken to be one.
func privateGroup(gid uint32) bool {
	me, err := user.Current()
	if err != nil {
		return false
	}
	group, err := user.LookupGroupId(strconv.FormatUint(uint64(gid), 10))
	return err == nil && group.Name == me.Username
}

// changeableByOthers says whether someone who is not the person or root could
// change a file, or replace what is in a folder.
func changeableByOthers(uid, gid uint32, mode fs.FileMode, who account) bool {
	// Whoever owns a folder can replace what is in it.
	if uid != 0 && int(uid) != who.uid {
		return true
	}
	// In a sticky folder, such as /tmp, only the owner can replace a file.
	if mode.IsDir() && mode&fs.ModeSticky != 0 {
		return false
	}
	if mode.Perm()&0o002 != 0 {
		return true
	}
	if mode.Perm()&0o020 == 0 {
		return false
	}
	// A group that can write: root chose it, or it holds only administrators,
	// who can change anything anyway, or only the person. Others, such as
	// "staff" on a Mac, hold every account.
	const macAdmin = 80
	return uid != 0 && gid != 0 && (who.goos != "darwin" || gid != macAdmin) && !who.private(gid)
}

// safe refuses a program that another user could change, by the file itself or
// by a folder above it.
func safe(path string, info fs.FileInfo) error {
	who := currentAccount()
	for {
		uid, gid, ok := ownerOf(info)
		if !ok || changeableByOthers(uid, gid, info.Mode(), who) {
			return fmt.Errorf("%w: see %s", ErrUnsafe, path)
		}
		if path == filepath.Dir(path) {
			return nil
		}
		path = filepath.Dir(path)
		var err error
		if info, err = os.Stat(path); err != nil {
			return fmt.Errorf("failed to check %s: %w", path, err)
		}
	}
}

// executable says whether the file may be started at all.
func executable(info fs.FileInfo) bool { return info.Mode().Perm()&0o111 != 0 }
