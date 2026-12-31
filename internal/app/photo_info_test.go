package app

import (
	"cullsnap/internal/jobs"
	"cullsnap/internal/photoinfo"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func photoInfoApp(t *testing.T) *App {
	t.Helper()
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return NewApp(store)
}

// fakeReader replaces the reading of files, and counts the reads.
func fakeReader(t *testing.T, read func(path string) (photoinfo.Info, error)) *atomic.Int32 {
	t.Helper()
	var reads atomic.Int32
	original := photoInfoRead
	photoInfoRead = func(path string) (photoinfo.Info, error) {
		reads.Add(1)
		return read(path)
	}
	t.Cleanup(func() { photoInfoRead = original })
	return &reads
}

func putFile(t *testing.T, path, content string, modified time.Time) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	require.NoError(t, os.Chtimes(path, modified, modified))
}

func TestPhotoInfo(t *testing.T) {
	a := photoInfoApp(t)
	dir := t.TempDir()
	modified := time.Date(2026, 5, 2, 10, 0, 0, 0, time.Local)
	burst := filepath.Join(dir, "burst.jpg")
	undated := filepath.Join(dir, "undated.jpg")
	putFile(t, burst, "one", modified)
	putFile(t, undated, "two", modified)
	putFile(t, filepath.Join(dir, "clip.mp4"), "video", modified)
	reads := fakeReader(t, func(path string) (photoinfo.Info, error) {
		if path == burst {
			return photoinfo.Info{TakenAt: "2026-05-01T14:03:09.07", Width: 60, Height: 40, Orientation: 1}, nil
		}
		return photoinfo.Info{Width: 40, Height: 60}, nil
	})

	infos, err := a.GetPhotoInfo(dir)
	require.NoError(t, err)
	assert.Empty(t, infos, "nothing is read yet")

	require.NoError(t, a.ReadPhotoInfo(dir))
	assert.Equal(t, int32(2), reads.Load(), "videos are not read")
	infos, err = a.GetPhotoInfo(dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, []PhotoInfo{
		{Path: burst, TakenAt: "2026-05-01T14:03:09.07", Width: 60, Height: 40, Orientation: 1},
		{Path: undated, TakenAt: "2026-05-02T10:00:00.000", DateFromFile: true, Width: 40, Height: 60},
	}, infos)

	require.NoError(t, a.ReadPhotoInfo(dir))
	assert.Equal(t, int32(2), reads.Load(), "known photos are not read again")

	// Replaced by a file of the same size with an older date.
	putFile(t, burst, "new", modified.Add(-time.Hour))
	infos, err = a.GetPhotoInfo(dir)
	require.NoError(t, err)
	assert.Len(t, infos, 1)
	require.NoError(t, a.ReadPhotoInfo(dir))
	assert.Equal(t, int32(3), reads.Load())
}

func TestReadPhotoInfo_FailuresAndPanics(t *testing.T) {
	a := photoInfoApp(t)
	dir := t.TempDir()
	for _, name := range []string{"good.jpg", "bad.jpg", "panics.jpg"} {
		putFile(t, filepath.Join(dir, name), name, time.Now())
	}
	reads := fakeReader(t, func(path string) (photoinfo.Info, error) {
		switch filepath.Base(path) {
		case "bad.jpg":
			return photoinfo.Info{}, os.ErrPermission
		case "panics.jpg":
			panic("boom")
		}
		return photoinfo.Info{Width: 1, Height: 1}, nil
	})

	require.NoError(t, a.ReadPhotoInfo(dir))
	list := a.GetJobs()
	require.Len(t, list, 1)
	assert.Equal(t, jobs.Partial, list[0].State)
	assert.Equal(t, int64(3), list[0].Done)
	assert.Equal(t, "The date and size of 2 photos could not be read.", list[0].Message)
	infos, err := a.GetPhotoInfo(dir)
	require.NoError(t, err)
	assert.Len(t, infos, 1)
	require.NoError(t, a.ReadPhotoInfo(dir))
	assert.Equal(t, int32(5), reads.Load(), "failed photos are tried again")
}

func TestReadPhotoInfo_AnotherFolderEndsIt(t *testing.T) {
	a := photoInfoApp(t)
	dir := t.TempDir()
	for i := range 20 {
		putFile(t, filepath.Join(dir, string(rune('a'+i))+".jpg"), "x", time.Now())
	}
	started := make(chan struct{}, 20)
	release := make(chan struct{})
	reads := fakeReader(t, func(string) (photoinfo.Info, error) {
		started <- struct{}{}
		<-release
		return photoinfo.Info{Width: 1, Height: 1}, nil
	})

	done := make(chan error)
	go func() { done <- a.ReadPhotoInfo(dir) }()
	<-started
	a.replaceInfoRead(nil) // as ScanDirectory does
	close(release)
	require.NoError(t, <-done)
	require.Len(t, a.GetJobs(), 1)
	assert.Equal(t, jobs.Cancelled, a.GetJobs()[0].State)
	assert.Less(t, reads.Load(), int32(20))

	// What was read is kept.
	infos, err := a.GetPhotoInfo(dir)
	require.NoError(t, err)
	assert.Len(t, infos, int(reads.Load()))
}
