//go:build !windows

package find

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWhatOthersCanChange(t *testing.T) {
	const me, other, macAdmin, own, staff = 501, 502, 80, 501, 20
	private := func(gid uint32) bool { return gid == own }
	linux := account{uid: me, goos: "linux", private: private}
	mac := account{uid: me, goos: "darwin", private: private}
	tests := []struct {
		name     string
		uid, gid uint32
		mode     fs.FileMode
		who      account
		want     bool
	}{
		{"mine", me, staff, 0o755, linux, false},
		{"root's", 0, 0, 0o755, linux, false},
		{"another's", other, own, 0o755, linux, true},
		{"everyone writes", me, own, 0o757, linux, true},
		{"everyone writes a folder", 0, 0, fs.ModeDir | 0o777, linux, true},
		{"a sticky folder of root", 0, 0, fs.ModeDir | fs.ModeSticky | 0o777, linux, false},
		{"a sticky folder of another", other, 0, fs.ModeDir | fs.ModeSticky | 0o777, linux, true},
		{"a sticky file", me, own, fs.ModeSticky | 0o757, linux, true},
		{"a shared group", me, staff, 0o775, linux, true},
		{"a shared group on a Mac", me, staff, 0o775, mac, true},
		{"a group root chose", 0, staff, 0o775, linux, false},
		{"root's group", me, 0, 0o775, linux, false},
		{"my own group", me, own, 0o775, linux, false},
		{"a Mac's administrators", me, macAdmin, 0o775, mac, false},
		{"group 80 elsewhere", me, macAdmin, 0o775, linux, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, changeableByOthers(test.uid, test.gid, test.mode, test.who))
		})
	}
}

func TestCheckRefusesWhatOthersCanChange(t *testing.T) {
	tests := map[string]func(t *testing.T, dir, program string){
		"writable file":   func(t *testing.T, _, program string) { require.NoError(t, os.Chmod(program, 0o757)) },
		"writable folder": func(t *testing.T, dir, _ string) { require.NoError(t, os.Chmod(dir, 0o777)) },
		"writable folder above": func(t *testing.T, dir, _ string) {
			require.NoError(t, os.Chmod(filepath.Dir(dir), 0o777))
		},
		"another's file":         func(t *testing.T, _, program string) { giveAway(t, program) },
		"another's folder":       func(t *testing.T, dir, _ string) { giveAway(t, dir) },
		"another's folder above": func(t *testing.T, dir, _ string) { giveAway(t, filepath.Dir(dir)) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "above", "bin")
			program := filepath.Join(dir, "agent")
			write(t, program, "x")
			_, err := Check(program)
			require.NoError(t, err)
			change(t, dir, program)
			_, err = Check(program)
			assert.ErrorIs(t, err, ErrUnsafe)
		})
	}
}

// giveAway makes a file or folder count as another account's.
func giveAway(t *testing.T, path string) {
	t.Helper()
	path, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	given, err := os.Stat(path)
	require.NoError(t, err)
	before := ownerOf
	t.Cleanup(func() { ownerOf = before })
	ownerOf = func(info fs.FileInfo) (uint32, uint32, bool) {
		uid, gid, ok := before(info)
		if os.SameFile(info, given) {
			uid = uint32(os.Getuid()) + 1
		}
		return uid, gid, ok
	}
}

func TestCheckRefusesWhatCannotBeStarted(t *testing.T) {
	dir := t.TempDir()
	_, err := Check(dir)
	assert.Error(t, err, "a folder is no program")

	text := filepath.Join(dir, "notes")
	write(t, text, "x")
	require.NoError(t, os.Chmod(text, 0o644))
	_, err = Check(text)
	assert.Error(t, err, "no right to run it")

	shim := filepath.Join(dir, "volta-shim")
	write(t, shim, "x")
	require.NoError(t, os.Symlink(shim, filepath.Join(dir, "gemini")))
	_, err = Check(filepath.Join(dir, "gemini"))
	assert.Error(t, err, "it would not know which command is meant")
}
