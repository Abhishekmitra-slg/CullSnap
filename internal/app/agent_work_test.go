package app

import (
	"context"
	"cullsnap/internal/actions"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentLibraryCutsOutFacesWithoutNames(t *testing.T) {
	a := photoInfoApp(t)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = cache
	a.FullPicture = func(path string) (io.ReadSeekCloser, error) { return os.Open(path) }
	l := agentLibrary{a}
	ctx := context.Background()
	path := detailsJPEG(t, "one.jpg")
	dir := filepath.Dir(path)

	faces, total, err := l.Faces(ctx, dir, path)
	require.NoError(t, err)
	assert.Empty(t, faces, "not analyzed")
	assert.Zero(t, total)

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path, FaceCount: 2, FileSize: info.Size(), FileModified: info.ModTime().UnixNano()}))
	shown, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Ada"})
	require.NoError(t, err)
	hidden, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Passer-by"})
	require.NoError(t, err)
	require.NoError(t, a.store.HideFaceCluster(actor(a.store), hidden, true))
	require.NoError(t, a.store.ReplaceFaceDetections(actor(a.store), path, []storage.FaceDetection{
		{PhotoPath: path, ClusterID: &shown, BboxX: 120, BboxY: 90, BboxW: 60, BboxH: 60, EyeBlink: 0.9},
		{PhotoPath: path, ClusterID: &hidden, BboxW: 30, BboxH: 30},
	}, 0))

	faces, total, err = l.Faces(ctx, dir, path)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, faces, 2)
	assert.Equal(t, int(shown), faces[0].Person)
	assert.NotEmpty(t, faces[0].Eyes)
	assert.Zero(t, faces[1].Person, "a hidden person is not told")
	assert.Positive(t, faces[0].Picture.Width)
	assert.NotEmpty(t, faces[0].Picture.JPEG)
}

func TestAgentLibraryReadsRankingsByPersonsNumber(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	ada, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Ada"})
	require.NoError(t, err)
	for _, label := range []string{"Ada", "Nobody"} {
		require.NoError(t, a.store.SaveVLMRanking(actor(a.store), storage.VLMRankingGroupRow{
			FolderPath: dir, GroupLabel: label, PhotoCount: 2,
			Rankings: []storage.VLMRankingRow{{PhotoPath: second, Rank: 2}, {PhotoPath: first, Rank: 1}},
		}))
	}

	rankings, err := l.Rankings(context.Background(), dir)
	require.NoError(t, err)
	assert.Equal(t, []actions.Ranking{{Person: int(ada), Files: []string{first, second}}}, rankings)
}

func TestAgentLibraryStartsWorkOnlyWhereItCan(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	ctx := context.Background()
	dir := filepath.Dir(detailsJPEG(t, "one.jpg"))

	_, err := l.StartAnalysis(ctx, dir)
	var refused *actions.Error
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, actions.CodeRefused, refused.Code)

	stop, err := l.FindSimilar(ctx, dir)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		again, err := l.FindSimilar(ctx, dir)
		if err != nil {
			return false
		}
		again()
		return true
	}, 10*time.Second, 10*time.Millisecond, "the search gives its turn back")
	assert.False(t, stop(), "a search that ended can't be stopped")
}

func TestAgentLibraryDoesNotSearchOverAChoice(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	ctx := context.Background()
	first := detailsJPEG(t, "one.jpg")
	dir := filepath.Dir(first)
	data, err := os.ReadFile(first)
	require.NoError(t, err)
	second := filepath.Join(dir, "two.jpg")
	require.NoError(t, os.WriteFile(second, data, 0o600))
	_, err = a.moves.FindDuplicates(ctx, dir, similarThreshold)
	require.NoError(t, err)
	require.NoError(t, a.moves.SetSimilarKeep(ctx, dir, second, true))

	_, err = l.FindSimilar(ctx, dir)
	var refused *actions.Error
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, actions.CodeRefused, refused.Code)
}
