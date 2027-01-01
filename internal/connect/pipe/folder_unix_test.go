//go:build !windows

package pipe

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheSocketsFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	require.NoError(t, os.Mkdir(dir, 0o700))
	assert.NoError(t, checkFolderOf(dir, os.Getuid()))
	assert.Error(t, checkFolderOf(dir, os.Getuid()+1), "another user's")

	link := dir + "-link"
	require.NoError(t, os.Symlink(dir, link))
	assert.Error(t, checkFolderOf(link, os.Getuid()), "a link")

	require.NoError(t, os.Chmod(dir, 0o750))
	assert.Error(t, checkFolderOf(dir, os.Getuid()), "open to the group")
	assert.ErrorIs(t, checkFolderOf(dir+"-gone", os.Getuid()), fs.ErrNotExist)
}
