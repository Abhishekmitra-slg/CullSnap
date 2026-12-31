package sidecar

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestAttributesStay(t *testing.T) {
	dir := t.TempDir()
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
	put(t, photo, nil)
	put(t, side, rated(t, 2))
	if err := unix.Setxattr(side, "user.tag", []byte("Red"), 0); err != nil {
		t.Skip("this disk has no attributes:", err)
	}

	_, err := list(t, dir).Write(context.Background(), photo, 2, 3)
	require.NoError(t, err)

	value := make([]byte, 16)
	size, err := unix.Getxattr(side, "user.tag", value)
	require.NoError(t, err)
	assert.Equal(t, "Red", string(value[:size]))
}
