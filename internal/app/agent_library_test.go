package app

import (
	"context"
	"cullsnap/internal/actions"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentLibraryReadsWhatTheWindowShows(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	ctx := context.Background()
	jpg := detailsJPEG(t, "one.jpg")
	dir := filepath.Dir(jpg)

	require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: jpg, FaceCount: 1, SharpnessScore: 0.5, Provider: "test"}))
	shown, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Ada"})
	require.NoError(t, err)
	hidden, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: dir, Label: "Passer-by"})
	require.NoError(t, err)
	require.NoError(t, a.store.HideFaceCluster(actor(a.store), hidden, true))
	for _, cluster := range []int64{shown, hidden} {
		_, err = a.store.SaveFaceDetection(actor(a.store), &storage.FaceDetection{PhotoPath: jpg, ClusterID: &cluster})
		require.NoError(t, err)
	}
	require.NoError(t, a.store.SetConfig(vlm.ConfigKeyCustomInstructions, "Eyes open."))

	index, err := l.Photos(ctx, dir)
	require.NoError(t, err)
	require.Len(t, index.Photos, 1)
	assert.Equal(t, jpg, index.Photos[0].Shown)

	scores, err := l.Scores(ctx, dir)
	require.NoError(t, err)
	require.Contains(t, scores, jpg)
	assert.Equal(t, 1, scores[jpg].Faces)
	assert.Positive(t, scores[jpg].Overall)

	people, err := l.People(ctx, dir)
	require.NoError(t, err)
	assert.Equal(t, []int{int(shown)}, people[jpg], "a hidden person is not told")

	groups, err := l.Groups(ctx, dir)
	require.NoError(t, err)
	assert.Empty(t, groups, "nothing was searched")

	opinion, err := l.Opinion(ctx, jpg)
	require.NoError(t, err)
	require.NotNil(t, opinion)
	assert.Equal(t, 1, opinion.Faces)
	assert.InDelta(t, 0.5, opinion.Sharpness, 1e-9)
	none, err := l.Opinion(ctx, filepath.Join(dir, "two.jpg"))
	require.NoError(t, err)
	assert.Nil(t, none)

	taken, err := l.Exposure(ctx, jpg)
	require.NoError(t, err)
	assert.Equal(t, actions.Taken{}, taken, "a picture without these details")

	text, err := l.Instructions(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Eyes open.", text)

	assert.Empty(t, l.Jobs())
	assert.Equal(t, actions.Analyses{}, l.CanAnalyze(ctx))

	_, err = l.Picture(ctx, jpg)
	require.Error(t, err, "without a thumbnail cache there is no loader")

	thumbs, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	a.thumbCache = thumbs
	picture, err := l.Picture(ctx, jpg)
	require.NoError(t, err)
	assert.Equal(t, 40, picture.Width, "a picture is never enlarged")
	assert.NotEmpty(t, picture.JPEG)
}

func TestAgentLibraryShowsPairsAsTheWindowDoes(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	for stored, want := range map[string]bool{"": true, "not json": true, `{"sidebar":200}`: true, `{"pairs":false}`: false, `{"pairs":true}`: true} {
		require.NoError(t, a.store.SetConfig(layoutKey, stored))
		assert.Equal(t, want, l.pairs(), stored)
	}
}

func TestAgentLibraryNamesAGroupByItsFirstFile(t *testing.T) {
	a := photoInfoApp(t)
	l := agentLibrary{a}
	first := detailsJPEG(t, "one.jpg")
	dir := filepath.Dir(first)
	second := filepath.Join(dir, "two.jpg")
	data, err := os.ReadFile(first)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(second, data, 0o600))

	var rows []storage.SimilarFile
	for _, path := range []string{first, second} {
		info, err := os.Stat(path)
		require.NoError(t, err)
		rows = append(rows, storage.SimilarFile{Group: 5, Path: path, Keep: path == first, Size: info.Size(), Modified: info.ModTime().UnixNano()})
	}
	require.NoError(t, a.store.ReplaceSimilarGroups(dir, rows))

	groups, err := l.Groups(context.Background(), dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]actions.Group{first: {Key: first, Keep: true}, second: {Key: first}}, groups)
}
