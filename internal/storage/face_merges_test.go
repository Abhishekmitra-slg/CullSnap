package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAMergeAndItsUndoGiveTheSameGroups(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	people := make([]int64, 3)
	for i, name := range []string{"Asha", "Ben", "Cleo"} {
		id, err := store.SaveFaceCluster(by, &FaceCluster{FolderPath: "/photos", Label: name, PhotoCount: i + 1})
		require.NoError(t, err)
		_, err = store.SaveFaceDetection(by, &FaceDetection{PhotoPath: "/photos/" + name + ".jpg", ClusterID: &id})
		require.NoError(t, err)
		people[i] = id
	}
	require.NoError(t, store.HideFaceCluster(by, people[0], true))
	before, err := store.GetAllFaceClusters("/photos")
	require.NoError(t, err)

	_, err = store.UndoFaceMerge(by, people[1])
	require.ErrorIs(t, err, ErrNoMerge)

	require.NoError(t, store.MergeFaceClusters(by, people[0], people[1]))
	require.NoError(t, store.MergeFaceClusters(by, people[1], people[2]))
	into, label, err := store.LatestFaceMerge("/photos")
	require.NoError(t, err)
	assert.Equal(t, people[2], into)
	assert.Equal(t, "Ben", label)
	into, _, err = store.LatestFaceMerge("/elsewhere")
	require.NoError(t, err)
	assert.Zero(t, into)
	_, err = store.UndoFaceMerge(by, people[1])
	require.ErrorIs(t, err, ErrLaterMerge, "the later merge comes first")

	folder, err := store.UndoFaceMerge(by, people[2])
	require.NoError(t, err)
	assert.Equal(t, "/photos", folder)
	_, err = store.UndoFaceMerge(by, people[1])
	require.NoError(t, err)

	after, err := store.GetAllFaceClusters("/photos")
	require.NoError(t, err)
	assert.ElementsMatch(t, before, after)
	for i, name := range []string{"Asha", "Ben", "Cleo"} {
		faces, err := store.GetFaceDetections("/photos/" + name + ".jpg")
		require.NoError(t, err)
		require.Len(t, faces, 1)
		assert.Equal(t, people[i], *faces[0].ClusterID)
	}
}

func TestAnUndoLeavesAFaceThatIsWithSomebodyElseNow(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	people := make([]int64, 3)
	for i, name := range []string{"Asha", "Ben", "Cleo"} {
		id, err := store.SaveFaceCluster(by, &FaceCluster{FolderPath: "/photos", Label: name})
		require.NoError(t, err)
		people[i] = id
	}
	for _, photo := range []string{"/photos/a.jpg", "/photos/b.jpg"} {
		_, err := store.SaveFaceDetection(by, &FaceDetection{PhotoPath: photo, ClusterID: &people[0]})
		require.NoError(t, err)
	}
	require.NoError(t, store.MergeFaceClusters(by, people[0], people[1]))
	_, err := store.db.Exec(`UPDATE face_detections SET cluster_id = ? WHERE photo_path = ?`, people[2], "/photos/b.jpg")
	require.NoError(t, err)

	_, err = store.UndoFaceMerge(by, people[1])
	require.NoError(t, err)
	for photo, person := range map[string]int64{"/photos/a.jpg": people[0], "/photos/b.jpg": people[2]} {
		faces, err := store.GetFaceDetections(photo)
		require.NoError(t, err)
		require.Len(t, faces, 1)
		assert.Equal(t, person, *faces[0].ClusterID, photo)
	}
}

func TestAMergeCanNotBeUndoneOnceItsFacesAreGone(t *testing.T) {
	store := newTestStore(t)
	by := actor(store)
	gone, err := store.SaveFaceCluster(by, &FaceCluster{FolderPath: "/photos", Label: "Asha"})
	require.NoError(t, err)
	kept, err := store.SaveFaceCluster(by, &FaceCluster{FolderPath: "/photos", Label: "Ben"})
	require.NoError(t, err)
	_, err = store.SaveFaceDetection(by, &FaceDetection{PhotoPath: "/photos/a.jpg", ClusterID: &gone})
	require.NoError(t, err)
	require.NoError(t, store.MergeFaceClusters(by, gone, kept))

	require.NoError(t, store.ReplaceFaceDetections(by, "/photos/a.jpg", nil, 0))
	_, err = store.UndoFaceMerge(by, kept)
	require.ErrorIs(t, err, ErrMergeIsStale)
	people, err := store.GetAllFaceClusters("/photos")
	require.NoError(t, err)
	assert.Len(t, people, 1, "nothing is made again")

	require.NoError(t, store.DeleteFacesForFolder(by, "/photos"))
	_, err = store.UndoFaceMerge(by, kept)
	require.ErrorIs(t, err, ErrNoMerge)
}
