//go:build darwin || linux

package sidecar

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A file of another user has the owner's write bit, and we still may not write it.
func TestAnotherUsersFileIsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write every file")
	}
	// Only looked at: every system has this file, owned by root.
	_, err := writable("/etc/hosts")
	assert.ErrorIs(t, err, ErrRefused)
}
