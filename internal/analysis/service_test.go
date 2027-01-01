package analysis

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	cullImage "cullsnap/internal/image"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const folder = "/photos"

// newService returns a service on a real database that holds two photos of one
// person, and one photo that only waits for its description.
func newService(t *testing.T) *Service {
	t.Helper()
	logger.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })
	by, err := store.Person()
	require.NoError(t, err)
	embedding := []byte{0, 0, 128, 63, 0, 0, 0, 0} // the vector (1, 0)
	for name, sharpness := range map[string]float64{"soft.jpg": 0.2, "sharp.jpg": 0.9} {
		path := folder + "/" + name
		require.NoError(t, store.SaveAIScore(by, &storage.AIScore{PhotoPath: path, Provider: "model", SharpnessScore: sharpness, FaceCount: 1}))
		_, err = store.SaveFaceDetection(by, &storage.FaceDetection{PhotoPath: path, BboxW: 40, BboxH: 40, Embedding: embedding})
		require.NoError(t, err)
	}
	require.NoError(t, store.SaveAIScore(by, &storage.AIScore{PhotoPath: folder + "/waiting.jpg"}))
	return New(Deps{
		Store:       store,
		Weights:     scoring.DefaultWeights,
		Thumbs:      func() *cullImage.ThumbCache { return nil },
		PathAllowed: func(string) bool { return true },
		FullPicture: func() PictureSource { return nil },
		Undescribed: func(string) []string { return []string{folder + "/soft.jpg"} },
	})
}

func TestResultsAndPeople(t *testing.T) {
	s := newService(t)
	by, err := s.store.Person()
	require.NoError(t, err)
	require.Equal(t, 1, s.ClusterFaces(by, folder))

	results, err := s.Results(folder)
	require.NoError(t, err)
	assert.Len(t, results.Scores, 2, "a photo that waits for its description has no score to show")
	require.Len(t, results.Clusters, 1)
	assert.Equal(t, 2, results.Clusters[0].PhotoCount)
	assert.Equal(t, []string{folder + "/soft.jpg"}, results.Undescribed)

	person := int(results.Clusters[0].ID)
	require.NoError(t, s.RenamePerson(person, "Mia"))
	require.NoError(t, s.HidePerson(person, true))
	results, err = s.Results(folder)
	require.NoError(t, err)
	assert.Empty(t, results.Clusters)
	require.Len(t, results.HiddenClusters, 1)
	assert.Equal(t, "Mia", results.HiddenClusters[0].Label)

	path, best := s.BestPhoto(nil)
	assert.Empty(t, path)
	assert.Zero(t, best)
	scores := s.ComparableScores([]string{folder + "/soft.jpg", folder + "/sharp.jpg"})
	assert.Greater(t, scores[folder+"/sharp.jpg"], scores[folder+"/soft.jpg"])

	photo, err := s.PhotoScore(folder + "/sharp.jpg")
	require.NoError(t, err)
	assert.Len(t, photo.Detections, 1)
	rankings, err := s.Rankings(folder)
	require.NoError(t, err)
	assert.Empty(t, rankings)
}

func TestFacesOfAPhotoWithout(t *testing.T) {
	s := newService(t)

	faces, err := s.FaceCrops(context.Background(), folder+"/waiting.jpg")
	require.NoError(t, err)
	assert.Empty(t, faces)
	picture, err := s.PersonPicture(context.Background(), 1)
	require.NoError(t, err)
	assert.Empty(t, picture, "there are no pictures without a thumbnail cache")
}
