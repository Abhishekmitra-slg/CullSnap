package imports_test

import (
	"cullsnap/internal/imports"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// makePlaceholder turns an empty file into one that Go calls irregular, like the
// files that OneDrive keeps online.
func makePlaceholder(t *testing.T, path string) {
	t.Helper()
	write(t, path, "")
	name, err := windows.UTF16PtrFromString(path)
	require.NoError(t, err)
	file, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	require.NoError(t, err)
	defer func() { _ = windows.CloseHandle(file) }()

	// REPARSE_GUID_DATA_BUFFER with a tag that belongs to nobody.
	const tag = 0x00000123
	data := []byte("test")
	buffer := binary.LittleEndian.AppendUint32(nil, tag)
	buffer = binary.LittleEndian.AppendUint16(buffer, uint16(len(data)))
	buffer = binary.LittleEndian.AppendUint16(buffer, 0)
	buffer = append(buffer, "0123456789abcdef"...) // the GUID
	buffer = append(buffer, data...)
	var returned uint32
	require.NoError(t, windows.DeviceIoControl(file, windows.FSCTL_SET_REPARSE_POINT,
		&buffer[0], uint32(len(buffer)), nil, 0, &returned, nil))
}

func TestStaleCopyWithAnOnlineFileIsKept(t *testing.T) {
	e := newEnv(t)
	source := e.addDevice("phone", map[string]string{"a.jpg": "photo a"})
	_, err := e.store.Plan(source, filepath.Join(e.to, "phone"))
	require.NoError(t, err)
	online := filepath.Join(e.to, imports.HiddenPrefix+"1", "emptied.jpg")
	makePlaceholder(t, online)
	info, err := os.Lstat(online)
	require.NoError(t, err)
	require.Equal(t, fs.ModeIrregular, info.Mode().Type())
	assert.True(t, imports.IsFile(online, info.Mode()))

	res := runAll(t, e.copyOnly(e.mover()))
	assert.Len(t, res.Problems, 1)
	_, err = os.Lstat(online)
	assert.NoError(t, err, "the only copy of a photo is gone")
	require.Len(t, res.Moved, 1)
}
