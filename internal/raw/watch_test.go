package raw

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type failingAt struct {
	f    *os.File
	fail func(off int64, n int) bool
}

func (r failingAt) ReadAt(p []byte, off int64) (int, error) {
	if r.fail(off, len(p)) {
		return 0, &fs.PathError{Op: "read", Path: r.f.Name(), Err: errors.New("input/output error")}
	}
	return r.f.ReadAt(p, off)
}

func failReads(t *testing.T, fail func(off int64, n int) bool) {
	t.Helper()
	original := source
	source = func(f *os.File) io.ReaderAt { return failingAt{f, fail} }
	t.Cleanup(func() { source = original })
}

func TestReadFullPreview_FailedReads(t *testing.T) {
	path := writeCR3TempFile(t, "a.cr3", buildSyntheticCR3(minimalJPEG))
	_, err := ReadFullPreview(path)
	require.NoError(t, err)

	var pathErr *fs.PathError
	// Every read fails, so no preview is found, and the reason is kept.
	failReads(t, func(int64, int) bool { return true })
	_, err = ReadFullPreview(path)
	require.ErrorAs(t, err, &pathErr)
	_, err = CR3Exif(path)
	require.ErrorAs(t, err, &pathErr)

	// Only the first read fails, and another preview is still found.
	reads := 0
	failReads(t, func(int64, int) bool { reads++; return reads == 1 })
	data, err := ExtractFullPreview(path)
	require.NoError(t, err)
	assert.NotEmpty(t, data, "the viewer still gets the preview")
	reads = 0
	_, complete, err := ViewerPreview(path)
	require.NoError(t, err)
	assert.False(t, complete)
	reads = 0
	_, err = ReadFullPreview(path)
	require.ErrorIs(t, err, ErrPartlyRead)

	// The file is gone by the time its orientation is read.
	watch := &readWatch{}
	readOrientation(path+".gone.nef", ".nef", watch)
	require.Error(t, watch.err)
}
