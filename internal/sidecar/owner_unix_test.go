//go:build darwin || linux

package sidecar

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// otherGroup returns a group, not the usual one, that a file can be given.
func otherGroup(t *testing.T) int {
	t.Helper()
	if os.Geteuid() == 0 {
		return 2000
	}
	groups, err := os.Getgroups()
	require.NoError(t, err)
	for _, gid := range groups {
		if gid != os.Getegid() {
			return gid
		}
	}
	t.Skip("the user has one group only")
	return 0
}

func TestGroupStays(t *testing.T) {
	dir := t.TempDir()
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
	put(t, photo, nil)
	put(t, side, rated(t, 2))
	gid := otherGroup(t)
	require.NoError(t, os.Lchown(side, -1, gid))

	_, err := list(t, dir).Write(context.Background(), photo, 2, 3)
	require.NoError(t, err)

	info, err := os.Stat(side)
	require.NoError(t, err)
	stat, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)
	assert.Equal(t, uint32(gid), stat.Gid)
}

func TestLinkedFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
	put(t, photo, nil)
	put(t, side, rated(t, 2))
	other := filepath.Join(t.TempDir(), "other.xmp")
	if err := os.Link(side, other); err != nil {
		t.Skip("hard links cannot be made here:", err)
	}
	refused(t, dir, list(t, dir), 2, ErrRefused)
}
