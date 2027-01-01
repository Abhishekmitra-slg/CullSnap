package shoot

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	// The service logs what it does.
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// cases are the rules that the window's test reads too.
type cases struct {
	Pairs []struct {
		Name  string      `json:"name"`
		Paths []string    `json:"paths"`
		Raws  [][2]string `json:"raws"`
	} `json:"pairs"`
	Marks []struct {
		Name  string `json:"name"`
		Shown marks  `json:"shown"`
		Raw   marks  `json:"raw"`
		Want  marks  `json:"want"`
	} `json:"marks"`
}

func sharedCases(t *testing.T) cases {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "pairs.json"))
	require.NoError(t, err)
	var c cases
	require.NoError(t, json.Unmarshal(data, &c))
	require.NotEmpty(t, c.Pairs)
	require.NotEmpty(t, c.Marks)
	return c
}

func TestPairShots(t *testing.T) {
	for _, tt := range sharedCases(t).Pairs {
		t.Run(tt.Name, func(t *testing.T) {
			want := map[string]string{}
			for _, pair := range tt.Raws {
				want[pair[0]] = pair[1]
			}
			assert.Equal(t, want, pairShots(tt.Paths))
		})
	}
}

func TestPairMarks(t *testing.T) {
	for _, tt := range sharedCases(t).Marks {
		t.Run(tt.Name, func(t *testing.T) {
			assert.Equal(t, tt.Want, pairMarks(tt.Shown, tt.Raw))
		})
	}
}

// shootFolder returns a service and a folder with the named files.
func shootFolder(t *testing.T, names ...string) (*Service, *storage.SQLiteStore, string) {
	t.Helper()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "cullsnap.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	dir := t.TempDir()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(name), 0o644))
	}
	return New(Deps{Store: store}), store, dir
}

func TestIndexListsPhotosWithTheirMarks(t *testing.T) {
	s, store, dir := shootFolder(t, "a.CR3", "a.jpg", "b.jpg", "c.mp4", filepath.Join("day2", "d.jpg"))
	path := func(name string) string { return filepath.Join(dir, name) }
	require.NoError(t, store.SetFlags(actor(store), []string{path("a.CR3")}, dir, storage.FlagPick))
	require.NoError(t, store.SetFlags(actor(store), []string{path("b.jpg")}, dir, storage.FlagReject))
	require.NoError(t, store.SaveRatings(actor(store), []string{path("a.jpg")}, 2))
	require.NoError(t, store.SaveRatings(actor(store), []string{path("a.CR3")}, 4))
	require.NoError(t, store.MarkExported(actor(store), path(filepath.Join("day2", "d.jpg")), "/exports"))

	// One capture time still fits its file, the other is of a file that has changed.
	taken := time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local)
	require.NoError(t, os.Chtimes(path("a.jpg"), taken, taken))
	require.NoError(t, os.Chtimes(path("b.jpg"), taken, taken))
	require.NoError(t, store.SavePhotoInfos([]storage.PhotoInfo{
		{Path: path("a.jpg"), FileSize: int64(len("a.jpg")), FileModified: taken.UnixNano(), TakenAt: "2026-04-30T08:15:00.000"},
		{Path: path("b.jpg"), FileSize: 1, FileModified: taken.UnixNano(), TakenAt: "2026-04-30T09:00:00.000"},
	}))

	index, err := s.Index(context.Background(), dir, true)
	require.NoError(t, err)
	assert.Equal(t, dir, index.Dir)
	assert.Zero(t, index.Unreadable)
	require.Len(t, index.Photos, 4)
	a, b, video, d := index.Photos[0], index.Photos[1], index.Photos[2], index.Photos[3]

	assert.Equal(t, path("a.jpg"), a.Shown)
	assert.Equal(t, []string{path("a.jpg"), path("a.CR3")}, a.Files)
	assert.Equal(t, int64(len("a.jpg")), a.Size)
	assert.True(t, a.Picked)
	assert.False(t, a.Rejected)
	assert.Equal(t, 4, a.Stars)
	assert.Equal(t, "2026-04-30T08:15:00.000", a.TakenAt)
	assert.False(t, a.DateFromFile)

	assert.True(t, b.Rejected)
	assert.Equal(t, "2026-05-01T12:00:00.000", b.TakenAt)
	assert.True(t, b.DateFromFile)

	assert.True(t, video.Video)
	assert.True(t, d.Exported)
}

func TestIndexWithoutPairsListsFiles(t *testing.T) {
	s, store, dir := shootFolder(t, "a.CR3", "a.jpg")
	require.NoError(t, store.SetFlags(actor(store), []string{filepath.Join(dir, "a.CR3")}, dir, storage.FlagReject))

	index, err := s.Index(context.Background(), dir, false)
	require.NoError(t, err)
	require.Len(t, index.Photos, 2)
	assert.True(t, index.Photos[0].Rejected)
	assert.Equal(t, []string{filepath.Join(dir, "a.CR3")}, index.Photos[0].Files)
	assert.False(t, index.Photos[1].Rejected)
}

func TestIndexFails(t *testing.T) {
	t.Run("the folder is gone", func(t *testing.T) {
		s, _, dir := shootFolder(t)
		_, err := s.Index(context.Background(), filepath.Join(dir, "no such folder"), true)
		require.Error(t, err)
	})
	t.Run("the caller gave up", func(t *testing.T) {
		s, _, dir := shootFolder(t, "a.jpg")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := s.Index(ctx, dir, true)
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("the database is closed", func(t *testing.T) {
		s, store, dir := shootFolder(t, "a.jpg")
		require.NoError(t, store.Close())
		_, err := s.Index(context.Background(), dir, true)
		require.Error(t, err)
	})
}
