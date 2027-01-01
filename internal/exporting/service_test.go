package exporting

import (
	"context"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/storage"
	"cullsnap/internal/work"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRatings struct{ written int }

func (f *fakeRatings) WriteWaiting(context.Context) { f.written++ }

func newService(t *testing.T) (*Service, *fakeRatings, *jobs.List) {
	t.Helper()
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })
	rated, list := &fakeRatings{}, &jobs.List{}
	return New(Deps{Store: store, Ratings: rated, Locks: &photofiles.Locks{}, Jobs: list, Host: &work.Host{}}), rated, list
}

func photoFile(t *testing.T) model.Photo {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.jpg")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	return model.Photo{Path: path}
}

func TestExport(t *testing.T) {
	s, rated, list := newService(t)
	photo := photoFile(t)
	dest := t.TempDir()

	estimate, err := s.Estimate(context.Background(), []string{photo.Path}, model.ExportOptions{})
	require.NoError(t, err)
	assert.NotZero(t, estimate)

	result, err := s.Export(context.Background(), []model.Photo{photo}, dest, "Session", model.ExportOptions{})

	require.NoError(t, err)
	assert.Equal(t, []string{photo.Path}, result.Exported)
	assert.FileExists(t, filepath.Join(dest, "Session", "a.jpg"))
	assert.Equal(t, 1, rated.written)
	require.Len(t, list.Jobs(), 1)
	assert.Equal(t, JobExport, list.Jobs()[0].Kind)
	place, err := s.Place("", "Session")
	require.NoError(t, err)
	assert.Equal(t, dest, place.Destination)
	assert.True(t, place.FolderExists)
}

func TestNoExportToADestinationThatIsGone(t *testing.T) {
	s, _, list := newService(t)
	gone := filepath.Join(t.TempDir(), "usb")

	_, err := s.Export(context.Background(), []model.Photo{photoFile(t)}, gone, "Session", model.ExportOptions{})

	require.ErrorContains(t, err, "can't be found")
	assert.NoDirExists(t, gone)
	assert.Empty(t, list.Jobs())
	place, err := s.Place(gone, "Session")
	require.NoError(t, err)
	assert.Equal(t, Place{Destination: gone, FreeBytes: -1, Missing: true}, place)
}
