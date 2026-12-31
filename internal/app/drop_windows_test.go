package app

import (
	"cullsnap/internal/hiddenexec"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A junction can be made without the privilege that a symbolic link needs.
func TestDroppedFolderFollowsAJunction(t *testing.T) {
	a := newShootsApp(t)
	target := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(target, "a.jpg"), []byte("x"), 0o600))
	link := filepath.Join(t.TempDir(), "junction")
	out, err := hiddenexec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	require.NoError(t, err, string(out))

	got, err := a.DroppedFolder([]string{link})

	require.NoError(t, err)
	assert.Equal(t, filepath.Clean(target), got)
}
